package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"yia-link/internal/terminal"
)

func runChat(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cf commonFlags
	bindCommonFlags(fs, &cf)
	var (
		linkID         string
		sendText       string
		statusOnly     bool
		cloudMode      bool
		localMode      bool
		modelKey       string
		conversationID string
		contextMode    string
	)
	fs.StringVar(&linkID, "link-id", "", "optional active link_id (auto-discovers enabled binding when omitted)")
	fs.StringVar(&sendText, "send", "", "send a single message, stream its reply, and exit")
	fs.BoolVar(&statusOnly, "status", false, "print shared daemon status JSON and exit")
	fs.BoolVar(&cloudMode, "cloud", false, "open the shared cloud chat without requiring a local daemon")
	fs.BoolVar(&localMode, "local", false, "attach the original local daemon and keep its tool execution workflow")
	fs.StringVar(&modelKey, "model", "", "select a registered cloud model (sol | cc | neon | model ID)")
	fs.StringVar(&conversationID, "conversation", "", "resume a specific shared cloud conversation")
	fs.StringVar(&contextMode, "context", "project", "cloud chat context: project")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if localMode && (cloudMode || strings.TrimSpace(modelKey) != "" || strings.TrimSpace(conversationID) != "") {
		_, _ = fmt.Fprintln(stderr, "--local 不能同时选择云端模式、模型或云端聊天。")
		return 2
	}
	if !localMode && (cloudMode || strings.TrimSpace(modelKey) != "" || strings.TrimSpace(conversationID) != "" || strings.TrimSpace(cf.study) != "") {
		return runCloudChat(ctx, cf, cloudChatFlags{linkID: linkID, modelKey: modelKey, conversationID: conversationID, contextMode: contextMode, sendText: sendText, statusOnly: statusOnly}, stdin, stdout, stderr)
	}
	desc, err := terminal.DiscoverDescriptor(cf.stateDir, linkID)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "无法定位运行中的共享后台：%v\n提示：请确认本机 Yia Project Link 守护进程正在运行且已开启互通。\n", err)
		return 1
	}
	cli, err := terminal.NewClient(*desc)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "初始化本机终端客户端失败: %v\n", err)
		return 1
	}
	if statusOnly {
		snap, err := cli.Status(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "查询共享后台状态失败: %v\n", err)
			return 1
		}
		return writeJSON(stdout, stderr, snap)
	}
	refreshChatReference(ctx, cf, desc.LinkID, stderr)
	if strings.TrimSpace(sendText) != "" {
		if err := cli.SendAndWait(ctx, sendText, stdout, stderr); err != nil {
			_, _ = fmt.Fprintf(stderr, "发送或接收回复失败: %v\n", err)
			return 1
		}
		return 0
	}
	if err := cli.RunInteractive(ctx, stdin, stdout, stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "终端连接已断开: %v\n", err)
		return 1
	}
	return 0
}
