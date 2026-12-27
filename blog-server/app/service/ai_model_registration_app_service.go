package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"blog-server/domain/repo"
)

type aiRegisteredModel struct {
	option   do.AIModelOption
	provider repo.AIModelRepo
}

// ConfigureRegisteredModel 仅供启动装配新增云端适配器；沿用统一切换、生成和故障冷却用例。
func (s *AIAppService) ConfigureRegisteredModel(option do.AIModelOption, provider repo.AIModelRepo) error {
	if provider == nil {
		return common.ParamErr.WithMsg("模型适配器不能为空。")
	}
	if err := s.domain.ValidateModelRegistration(option, s.modelOptions()); err != nil {
		return err
	}
	s.registeredModels = append(s.registeredModels, aiRegisteredModel{option: option, provider: provider})
	return nil
}
