package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	quoteDateLayout    = "2006-01-02"
	quoteMaxExcludeLen = 64
	quoteMaxTextRunes  = 500
	quoteDefaultLang   = "zh-CN"
)

// QuoteDomainService 维护名言查询参数校验与上游名言内容清洗规则，不发 HTTP、不接触缓存。
type QuoteDomainService struct{}

func NewQuoteDomainService() *QuoteDomainService {
	return &QuoteDomainService{}
}

// PrepareDaily 规范化每日名言查询日期；空值回退为当前日期，非严格 YYYY-MM-DD 直接拒绝。
func (s *QuoteDomainService) PrepareDaily(date string, now time.Time) (do.QuoteDailyQueryDO, error) {
	trimmed := strings.TrimSpace(date)
	if trimmed == "" {
		trimmed = now.Format(quoteDateLayout)
	}
	parsed, err := time.Parse(quoteDateLayout, trimmed)
	if err != nil || parsed.Format(quoteDateLayout) != trimmed {
		return do.QuoteDailyQueryDO{}, common.ParamErr.WithMsg("日期格式无效")
	}
	return do.QuoteDailyQueryDO{Date: trimmed}, nil
}

// PrepareRandom 校验随机名言排除 ID，仅允许长度不超过 64 的 [A-Za-z0-9_-] 字符。
func (s *QuoteDomainService) PrepareRandom(exclude string) (do.QuoteRandomQueryDO, error) {
	trimmed := strings.TrimSpace(exclude)
	if len(trimmed) > quoteMaxExcludeLen {
		return do.QuoteRandomQueryDO{}, common.ParamErr.WithMsg("exclude 参数无效")
	}
	for _, r := range trimmed {
		if !isValidQuoteExcludeRune(r) {
			return do.QuoteRandomQueryDO{}, common.ParamErr.WithMsg("exclude 参数无效")
		}
	}
	return do.QuoteRandomQueryDO{Exclude: trimmed}, nil
}

// SanitizeQuote 校验并清洗上游名言；正文为空或超长时拒绝，非安全来源链接会被清空。
func (s *QuoteDomainService) SanitizeQuote(raw *do.QuoteDO) (*do.QuoteDO, error) {
	if raw == nil {
		return nil, errors.New("quote is nil")
	}
	text := strings.TrimSpace(raw.Text)
	if text == "" || utf8.RuneCountInString(text) > quoteMaxTextRunes {
		return nil, errors.New("quote text invalid")
	}
	lang := strings.TrimSpace(raw.Lang)
	if lang == "" {
		lang = quoteDefaultLang
	}
	return &do.QuoteDO{
		ID:        strings.TrimSpace(raw.ID),
		Text:      text,
		Author:    strings.TrimSpace(raw.Author),
		Source:    strings.TrimSpace(raw.Source),
		SourceURL: sanitizeQuoteSourceURL(raw.SourceURL),
		Category:  strings.TrimSpace(raw.Category),
		Lang:      lang,
		FetchedAt: raw.FetchedAt,
	}, nil
}

func isValidQuoteExcludeRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '_' || r == '-'
}

func sanitizeQuoteSourceURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return ""
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" || parsed.Hostname() == "" {
		return ""
	}
	return trimmed
}
