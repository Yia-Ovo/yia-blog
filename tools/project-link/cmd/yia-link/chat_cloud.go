package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"yia-link/internal/client"
	"yia-link/internal/cloudchat"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type cloudChatFlags struct {
	linkID, modelKey, conversationID, contextMode, sendText string
	statusOnly                                              bool
}

func runCloudChat(ctx context.Context, cf commonFlags, flags cloudChatFlags, stdin io.Reader, stdout, stderr io.Writer) int {
	if strings.TrimSpace(cf.server) == "" || strings.TrimSpace(cf.token) == "" {
		_, _ = fmt.Fprintln(stderr, "云端聊天需要已配对设备的服务器连接。请使用原有项目启动入口，或配置 YIA_LINK_SERVER 与 YIA_LINK_TOKEN。")
		return 1
	}
	store, err := state.NewStore(cf.stateDir)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "读取本机项目关联失败。", err)
		return 1
	}
	linkID, err := discoverCloudLink(store, flags.linkID, cf.projects)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	api, err := client.NewHTTPClient(cf.server, cf.token, nil)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "初始化云端连接失败。", err)
		return 1
	}
	session, err := cloudchat.New(api, cloudchat.Options{StateDir: store.Dir(), LinkID: linkID, StudyID: strings.TrimSpace(cf.study), ModelKey: flags.modelKey, ConversationID: strings.TrimSpace(flags.conversationID), ContextMode: flags.contextMode})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	view, err := session.Open(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "恢复共享云端聊天失败。", err)
		return 1
	}
	if flags.statusOnly {
		return writeJSON(stdout, stderr, view)
	}
	if flags.modelKey != "" && view.Conversation.ModelKey != cloudchat.NormalizeModel(flags.modelKey) {
		_, _ = fmt.Fprintln(stderr, "当前仍有待核对请求，暂未切换模型；使用 /check 查询原请求。")
		if strings.TrimSpace(flags.sendText) != "" {
			return 1
		}
	}
	if strings.TrimSpace(flags.sendText) != "" {
		if err := session.SendAndWait(ctx, flags.sendText, stdout, stderr); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	if err := session.RunInteractive(ctx, stdin, stdout, stderr); err != nil {
		if errors.Is(err, context.Canceled) {
			return 0
		}
		_, _ = fmt.Fprintln(stderr, "云端窗口已断开。", err)
		return 1
	}
	return 0
}

// discoverCloudLink 只读取本机关联，不要求 daemon 在线，也不改引擎绑定。
func discoverCloudLink(store *state.Store, requested, projects string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if !protocol.IsValidProjectLinkID(requested) {
			return "", errors.New("项目关联标识无效。")
		}
		return requested, nil
	}
	local, err := store.Load()
	if err != nil {
		return "", err
	}
	allowed := map[string]bool{}
	for _, value := range strings.Split(projects, ",") {
		if value = strings.TrimSpace(value); value != "" {
			allowed[value] = true
		}
	}
	cwd, _ := os.Getwd()
	var best state.Binding
	found, bestMatches := false, false
	for _, binding := range local.Bindings {
		if !protocol.IsValidProjectLinkID(binding.LinkID) || (len(allowed) != 0 && !allowed[binding.ProjectID]) {
			continue
		}
		matches := cloudBindingMatchesCWD(binding.LocalRoot, cwd)
		if !found || (matches && !bestMatches) || (matches == bestMatches && binding.UpdatedAt.After(best.UpdatedAt)) {
			best, found, bestMatches = binding, true, matches
		}
	}
	if !found {
		return "", errors.New("没有可接续的本机项目关联；请指定 --link-id 或先完成项目配对。")
	}
	return best.LinkID, nil
}

func cloudBindingMatchesCWD(root, cwd string) bool {
	if root == "" || cwd == "" {
		return false
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return false
	}
	if strings.EqualFold(filepath.Clean(root), filepath.Clean(cwd)) {
		return true
	}
	relative, err := filepath.Rel(root, cwd)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
