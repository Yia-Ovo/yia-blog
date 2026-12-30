package result

import (
	"blog-server/domain/do"
)

// AdminBaseFromDO 投影领域资料为独立用例结果。
func AdminBaseFromDO(do *do.AdminDO) AdminBaseResult {
	return AdminBaseResult{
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

// AdminInfoFromDO 投影领域资料为独立用例结果。
func AdminInfoFromDO(do *do.AdminDO) *AdminInfoResult {
	return &AdminInfoResult{
		AdminBaseResult: AdminBaseFromDO(do),
		LastLoginAt:     do.LastLoginAt,
		CreateAt:        do.CreateAt,
		UpdateAt:        do.UpdateAt,
	}
}
