package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
	infraConvert "blog-server/infra/convert"
	"blog-server/infra/model"
)

// AdminModelToDO Model转DO
func AdminModelToDO(model *model.AdminModel) *do.AdminDO {
	return infraConvert.AdminModelToDO(model)
}

// AdminDOToModel 领域对象转 GORM 模型。
// 入参 nil 返回 nil，由调用方在第一次解引用前判空（convert 层统一 nil 契约）。
// 空值防穿透缓存不依赖本函数返回空对象：isEmptyAdmin 同时接受 nil 与 ID==0。
func AdminDOToModel(do *do.AdminDO) *model.AdminModel {
	return infraConvert.AdminDOToModel(do)
}

// AdminDOToAdminBaseDTO DO转基础DTO（登录用）
func AdminDOToAdminBaseDTO(do *do.AdminDO) dto.AdminBaseDTO {
	return dto.AdminBaseDTO{
		ID:           do.ID,
		AdminName:    do.AdminName,
		Avatar:       do.Avatar,
		Role:         do.Role,
		Status:       do.Status,
		TokenVersion: do.TokenVersion,
		Email:        do.Email,
		Remark:       do.Remark,
		Permissions:  append([]string{}, do.Permissions...),
		ArticleScope: do.ArticleScope,
		IsOwner:      do.IsOwner,
	}
}

// AdminDOToAdminInfoData DO转详情DTO
func AdminDOToAdminInfoData(do *do.AdminDO) *dto.AdminInfoData {
	return &dto.AdminInfoData{
		AdminBaseDTO: AdminDOToAdminBaseDTO(do),
		LastLoginAt:  do.LastLoginAt,
		CreateAt:     do.CreateAt,
		UpdateAt:     do.UpdateAt,
	}
}
