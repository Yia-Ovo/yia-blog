package result

import (
	"blog-server/domain/do"
)

// PublicUserFromDO 投影领域资料为独立用例结果。
func PublicUserFromDO(user *do.UserDO) *PublicUserInfoResult {
	if user == nil {
		return nil
	}
	return &PublicUserInfoResult{
		ID:        user.ID,
		NickName:  user.NickName,
		Avatar:    user.Avatar,
		Signature: user.Signature,
	}
}

// UserBaseFromDO 投影领域资料为独立用例结果。
func UserBaseFromDO(do *do.UserDO) UserBaseResult {
	if do == nil {
		return UserBaseResult{}
	}
	return UserBaseResult{
		ID:           do.ID,
		NickName:     do.NickName,
		Avatar:       do.Avatar,
		Status:       do.Status,
		TokenVersion: do.TokenVersion,
		Gender:       do.Gender,
		Signature:    do.Signature,
		Email:        do.Email,
	}
}

// UserInfoFromDO 投影领域资料为独立用例结果。
func UserInfoFromDO(do *do.UserDO) *UserInfoResult {
	if do == nil {
		return nil
	}
	return &UserInfoResult{
		UserBaseResult: UserBaseFromDO(do),
		LastLoginAt:    do.LastLoginAt,
		CreateAt:       do.CreateAt,
		UpdateAt:       do.UpdateAt,
	}
}
