package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// AvatarUploadResultToDTO 在API边界投影结果，保留nil和集合语义。
func AvatarUploadResultToDTO(value *appresult.AvatarUploadResult) *dto.AvatarUploadResp {
	if value == nil {
		return nil
	}
	return &dto.AvatarUploadResp{
		Avatar: value.Avatar,
	}
}

// AvatarUploadResultListToDTO 在API边界投影结果，保留nil和集合语义。
func AvatarUploadResultListToDTO(values []appresult.AvatarUploadResult) []dto.AvatarUploadResp {
	if values == nil {
		return nil
	}
	output := make([]dto.AvatarUploadResp, len(values))
	for index := range values {
		output[index] = *AvatarUploadResultToDTO(&values[index])
	}
	return output
}
