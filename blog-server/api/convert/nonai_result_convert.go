package convert

import appresult "blog-server/app/result"

// NonAIResultToDTO 显式投影异构分页和详情中的用例结果，保留nil和空集合。
func NonAIResultToDTO(value interface{}) interface{} {
	switch value := value.(type) {
	case *appresult.PublicUserInfoResult:
		return PublicUserInfoResultToDTO(value)
	case appresult.PublicUserInfoResult:
		return *PublicUserInfoResultToDTO(&value)
	case []appresult.PublicUserInfoResult:
		return PublicUserInfoResultListToDTO(value)
	case *appresult.UserBaseResult:
		return UserBaseResultToDTO(value)
	case appresult.UserBaseResult:
		return *UserBaseResultToDTO(&value)
	case []appresult.UserBaseResult:
		return UserBaseResultListToDTO(value)
	case *appresult.UserInfoResult:
		return UserInfoResultToDTO(value)
	case appresult.UserInfoResult:
		return *UserInfoResultToDTO(&value)
	case []appresult.UserInfoResult:
		return UserInfoResultListToDTO(value)
	case *appresult.UserLoginResult:
		return UserLoginResultToDTO(value)
	case appresult.UserLoginResult:
		return *UserLoginResultToDTO(&value)
	case []appresult.UserLoginResult:
		return UserLoginResultListToDTO(value)
	case *appresult.AdminBaseResult:
		return AdminBaseResultToDTO(value)
	case appresult.AdminBaseResult:
		return *AdminBaseResultToDTO(&value)
	case []appresult.AdminBaseResult:
		return AdminBaseResultListToDTO(value)
	case *appresult.AdminInfoResult:
		return AdminInfoResultToDTO(value)
	case appresult.AdminInfoResult:
		return *AdminInfoResultToDTO(&value)
	case []appresult.AdminInfoResult:
		return AdminInfoResultListToDTO(value)
	case *appresult.AdminLoginResult:
		return AdminLoginResultToDTO(value)
	case appresult.AdminLoginResult:
		return *AdminLoginResultToDTO(&value)
	case []appresult.AdminLoginResult:
		return AdminLoginResultListToDTO(value)
	case *appresult.AdminListResult:
		return AdminListResultToDTO(value)
	case appresult.AdminListResult:
		return *AdminListResultToDTO(&value)
	case []appresult.AdminListResult:
		return AdminListResultListToDTO(value)
	case *appresult.AdminRoleAuditResult:
		return AdminRoleAuditResultToDTO(value)
	case appresult.AdminRoleAuditResult:
		return *AdminRoleAuditResultToDTO(&value)
	case []appresult.AdminRoleAuditResult:
		return AdminRoleAuditResultListToDTO(value)
	case *appresult.AdminRoleAuditListResult:
		return AdminRoleAuditListResultToDTO(value)
	case appresult.AdminRoleAuditListResult:
		return *AdminRoleAuditListResultToDTO(&value)
	case []appresult.AdminRoleAuditListResult:
		return AdminRoleAuditListResultListToDTO(value)
	case *appresult.AuthorInfoResult:
		return AuthorInfoResultToDTO(value)
	case appresult.AuthorInfoResult:
		return *AuthorInfoResultToDTO(&value)
	case []appresult.AuthorInfoResult:
		return AuthorInfoResultListToDTO(value)
	case *appresult.PageResult:
		return PageResultToDTO(value)
	case appresult.PageResult:
		return *PageResultToDTO(&value)
	case []appresult.PageResult:
		return PageResultListToDTO(value)
	case *appresult.ManagedArticleResult:
		return ManagedArticleResultToDTO(value)
	case appresult.ManagedArticleResult:
		return *ManagedArticleResultToDTO(&value)
	case []appresult.ManagedArticleResult:
		return ManagedArticleResultListToDTO(value)
	case *appresult.ManagedCommentResult:
		return ManagedCommentResultToDTO(value)
	case appresult.ManagedCommentResult:
		return *ManagedCommentResultToDTO(&value)
	case []appresult.ManagedCommentResult:
		return ManagedCommentResultListToDTO(value)
	case *appresult.CommentResult:
		return CommentResultToDTO(value)
	case appresult.CommentResult:
		return *CommentResultToDTO(&value)
	case []appresult.CommentResult:
		return CommentResultListToDTO(value)
	case *appresult.AvatarUploadResult:
		return AvatarUploadResultToDTO(value)
	case appresult.AvatarUploadResult:
		return *AvatarUploadResultToDTO(&value)
	case []appresult.AvatarUploadResult:
		return AvatarUploadResultListToDTO(value)
	case *appresult.ArticleImageUploadResult:
		return ArticleImageUploadResultToDTO(value)
	case appresult.ArticleImageUploadResult:
		return *ArticleImageUploadResultToDTO(&value)
	case []appresult.ArticleImageUploadResult:
		return ArticleImageUploadResultListToDTO(value)
	case *appresult.DailyAppearanceResult:
		return DailyAppearanceResultToDTO(value)
	case appresult.DailyAppearanceResult:
		return *DailyAppearanceResultToDTO(&value)
	case []appresult.DailyAppearanceResult:
		return DailyAppearanceResultListToDTO(value)
	case *appresult.WeatherLocationResult:
		return WeatherLocationResultToDTO(value)
	case appresult.WeatherLocationResult:
		return *WeatherLocationResultToDTO(&value)
	case []appresult.WeatherLocationResult:
		return WeatherLocationResultListToDTO(value)
	case *appresult.WeatherDataResult:
		return WeatherDataResultToDTO(value)
	case appresult.WeatherDataResult:
		return *WeatherDataResultToDTO(&value)
	case []appresult.WeatherDataResult:
		return WeatherDataResultListToDTO(value)
	case *appresult.WeatherCurrentResult:
		return WeatherCurrentResultToDTO(value)
	case appresult.WeatherCurrentResult:
		return *WeatherCurrentResultToDTO(&value)
	case []appresult.WeatherCurrentResult:
		return WeatherCurrentResultListToDTO(value)
	case *appresult.TrafficPublicSummaryResult:
		return TrafficPublicSummaryResultToDTO(value)
	case appresult.TrafficPublicSummaryResult:
		return *TrafficPublicSummaryResultToDTO(&value)
	case []appresult.TrafficPublicSummaryResult:
		return TrafficPublicSummaryResultListToDTO(value)
	case *appresult.TrafficBucketResult:
		return TrafficBucketResultToDTO(value)
	case appresult.TrafficBucketResult:
		return *TrafficBucketResultToDTO(&value)
	case []appresult.TrafficBucketResult:
		return TrafficBucketResultListToDTO(value)
	case *appresult.TrafficRouteStatResult:
		return TrafficRouteStatResultToDTO(value)
	case appresult.TrafficRouteStatResult:
		return *TrafficRouteStatResultToDTO(&value)
	case []appresult.TrafficRouteStatResult:
		return TrafficRouteStatResultListToDTO(value)
	case *appresult.TrafficRuntimeResult:
		return TrafficRuntimeResultToDTO(value)
	case appresult.TrafficRuntimeResult:
		return *TrafficRuntimeResultToDTO(&value)
	case []appresult.TrafficRuntimeResult:
		return TrafficRuntimeResultListToDTO(value)
	case *appresult.TrafficAdminMetricsResult:
		return TrafficAdminMetricsResultToDTO(value)
	case appresult.TrafficAdminMetricsResult:
		return *TrafficAdminMetricsResultToDTO(&value)
	case []appresult.TrafficAdminMetricsResult:
		return TrafficAdminMetricsResultListToDTO(value)
	case *appresult.NewsItemResult:
		return NewsItemResultToDTO(value)
	case appresult.NewsItemResult:
		return *NewsItemResultToDTO(&value)
	case []appresult.NewsItemResult:
		return NewsItemResultListToDTO(value)
	case *appresult.NewsProjectResult:
		return NewsProjectResultToDTO(value)
	case appresult.NewsProjectResult:
		return *NewsProjectResultToDTO(&value)
	case []appresult.NewsProjectResult:
		return NewsProjectResultListToDTO(value)
	case *appresult.NewsSourceResult:
		return NewsSourceResultToDTO(value)
	case appresult.NewsSourceResult:
		return *NewsSourceResultToDTO(&value)
	case []appresult.NewsSourceResult:
		return NewsSourceResultListToDTO(value)
	case *appresult.NewsListResult:
		return NewsListResultToDTO(value)
	case appresult.NewsListResult:
		return *NewsListResultToDTO(&value)
	case []appresult.NewsListResult:
		return NewsListResultListToDTO(value)
	case map[string]interface{}:
		if value == nil {
			return value
		}
		output := make(map[string]interface{}, len(value))
		for name, item := range value {
			output[name] = NonAIResultToDTO(item)
		}
		return output
	case []map[string]interface{}:
		if value == nil {
			return value
		}
		output := make([]map[string]interface{}, len(value))
		for index, item := range value {
			output[index] = NonAIResultToDTO(item).(map[string]interface{})
		}
		return output
	case []interface{}:
		if value == nil {
			return value
		}
		output := make([]interface{}, len(value))
		for index, item := range value {
			output[index] = NonAIResultToDTO(item)
		}
		return output
	default:
		return value
	}
}
