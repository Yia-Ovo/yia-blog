package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	_ "image/png"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// NormalizeAttachments 不信任客户端 MIME 或文件名；图片重新编码去掉元信息，文件只接受 UTF-8 正文。
func (s *AIDomainService) NormalizeAttachments(files []do.AIAttachment) ([]do.AIAttachment, error) {
	if len(files) > consts.AIAttachmentMaxCount {
		return nil, common.ParamErr.WithMsg("每次最多添加 3 个附件。")
	}
	result := make([]do.AIAttachment, 0, len(files))
	textRunes := 0
	for _, a := range files {
		if a.Name == "" || !utf8.ValidString(a.Name) || utf8.RuneCountInString(a.Name) > 120 || strings.ContainsAny(a.Name, "/\\") || strings.IndexFunc(a.Name, unicode.IsControl) >= 0 {
			return nil, common.ParamErr.WithMsg("附件文件名无效。")
		}
		switch a.MediaType {
		case "text/plain":
			ext := strings.ToLower(path.Ext(a.Name))
			allowed := []string{".txt", ".md", ".log", ".go", ".js", ".jsx", ".ts", ".tsx", ".json", ".css", ".html", ".sql", ".py", ".java", ".c", ".cpp", ".h", ".rs", ".sh", ".yaml", ".yml", ".toml", ".csv", ".xml"}
			runes := utf8.RuneCountInString(a.Data)
			if !slices.Contains(allowed, ext) || strings.TrimSpace(a.Data) == "" || len(a.Data) > consts.AITextFileMaxBytes || !utf8.ValidString(a.Data) || runes > consts.AITextFileMaxRunes || strings.IndexFunc(a.Data, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) >= 0 {
				return nil, common.ParamErr.WithMsg("文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。")
			}
			textRunes += runes
			if textRunes > consts.AIAttachmentTextMaxRunes {
				return nil, common.ParamErr.WithMsg("本次文字附件合计最多 12000 字。")
			}
		case "image/jpeg", "image/png":
			if len(a.Data) > base64.StdEncoding.EncodedLen(consts.AIImageMaxBytes) {
				return nil, common.ParamErr.WithMsg("图片过大，请压缩后重试。")
			}
			data, err := base64.StdEncoding.Strict().DecodeString(a.Data)
			if err != nil || len(data) == 0 || len(data) > consts.AIImageMaxBytes {
				return nil, common.ParamErr.WithMsg("图片内容无效。")
			}
			config, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || (format != "jpeg" && format != "png") || "image/"+format != a.MediaType || config.Width < 1 || config.Height < 1 || config.Width > consts.AIImageMaxDimension || config.Height > consts.AIImageMaxDimension {
				return nil, common.ParamErr.WithMsg("图片格式或尺寸无效，请重新选择照片。")
			}
			decoded, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, common.ParamErr.WithMsg("图片无法读取。")
			}
			var clean bytes.Buffer
			if err := jpeg.Encode(&clean, decoded, &jpeg.Options{Quality: 80}); err != nil || clean.Len() > consts.AIImageMaxBytes {
				return nil, common.ParamErr.WithMsg("图片过大，请压缩后重试。")
			}
			a.MediaType = "image/jpeg"
			a.Data = base64.StdEncoding.EncodeToString(clean.Bytes())
		default:
			return nil, common.ParamErr.WithMsg("暂时只支持图片、文字与代码文件。")
		}
		result = append(result, a)
	}
	return result, nil
}

// CheckAttachmentCapacity 保留账号级附件预算；删除旧对话即可释放容量，不影响纯文字提问。
func (s *AIDomainService) CheckAttachmentCapacity(state *do.AIState, files []do.AIAttachment) error {
	if len(files) == 0 {
		return nil
	}
	size := 0
	for _, c := range state.Conversations {
		for _, m := range c.Messages {
			for _, a := range m.Attachments {
				size += len(a.Data)
			}
		}
	}
	for _, a := range files {
		size += len(a.Data)
	}
	if size > consts.AIAttachmentStateMaxBytes {
		return common.ParamErr.WithMsg("附件空间已满，请先删除含附件的旧对话。")
	}
	return nil
}
