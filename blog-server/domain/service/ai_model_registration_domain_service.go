package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"regexp"
	"strings"
	"unicode/utf8"
)

var aiRegisteredModelID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ValidateModelRegistration 保留已有通道键，限制注册规模和可显示文字，不接受客户端注册。
func (s *AIDomainService) ValidateModelRegistration(option do.AIModelOption, existing []do.AIModelOption) error {
	if !aiRegisteredModelID.MatchString(option.ID) || option.ID == "neon" || option.ID == "codex" {
		return common.ParamErr.WithMsg("模型注册键无效。")
	}
	for _, key := range []string{consts.AIModelDefault, consts.AIModelSol, consts.AIModelCC, consts.AIModelGemini} {
		if option.ID == key {
			return common.ParamErr.WithMsg("内置模型键不能覆盖。")
		}
	}
	if strings.TrimSpace(option.Name) == "" || strings.TrimSpace(option.Model) == "" || !utf8.ValidString(option.Name) || !utf8.ValidString(option.Model) || utf8.RuneCountInString(option.Name) > 80 || utf8.RuneCountInString(option.Model) > 128 {
		return common.ParamErr.WithMsg("模型注册名称无效。")
	}
	if len(existing) >= consts.AIModelHealthMaxChannels {
		return common.ParamErr.WithMsg("模型注册数量已达上限。")
	}
	additional := 0
	for _, entry := range existing {
		if !s.IsKnownModelKey(entry.ID) {
			additional++
		}
	}
	if additional >= consts.AIModelHealthMaxChannels-consts.AIModelHealthChannelCount {
		return common.ParamErr.WithMsg("扩展模型注册数量已达上限。")
	}
	for _, entry := range existing {
		if entry.ID == option.ID {
			return common.ParamErr.WithMsg("模型注册键已存在。")
		}
	}
	return nil
}
