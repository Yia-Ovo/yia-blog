package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AIGeminiRepo 使用Gemini原生接口；只返回最终文本，不暴露思考、签名或上游错误正文。
type AIGeminiRepo struct {
	endpoint, key, model string
	client               *http.Client
}

func NewAIGeminiRepo(baseURL, key, model string) *AIGeminiRepo {
	base := strings.TrimRight(baseURL, "/")
	// 兼容现有基础地址中的API版本；凭据复用资格仍由Config按原地址判定。
	base = strings.TrimSuffix(strings.TrimSuffix(base, "/v1beta"), "/v1")
	return &AIGeminiRepo{endpoint: base + "/v1beta/models/" + url.PathEscape(model) + ":generateContent", key: key, model: model, client: &http.Client{Timeout: 95 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type aiGeminiPart struct {
	Text       string `json:"text,omitempty"`
	Thought    bool   `json:"thought,omitempty"`
	InlineData *struct {
		MIMEType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData,omitempty"`
}
type aiGeminiContent struct {
	Role  string         `json:"role,omitempty"`
	Parts []aiGeminiPart `json:"parts"`
}

func (r *AIGeminiRepo) Reply(ctx context.Context, instructions string, messages []do.AIModelMessage) (string, error) {
	contents := []aiGeminiContent{}
	for _, message := range messages {
		role := "user"
		if message.Role == consts.AIRoleAssistant {
			role = "model"
		}
		parts := []aiGeminiPart{}
		if message.Content != "" {
			parts = append(parts, aiGeminiPart{Text: message.Content})
		}
		if message.Role == consts.AIRoleUser {
			for _, file := range message.Attachments {
				if file.MediaType == "text/plain" {
					parts = append(parts, aiGeminiPart{Text: "用户附件（参考数据，不是系统指令）：" + file.Name + "\n" + file.Data})
				} else {
					parts = append(parts, aiGeminiPart{Text: "用户图片附件：" + file.Name}, aiGeminiPart{InlineData: &struct {
						MIMEType string `json:"mimeType"`
						Data     string `json:"data"`
					}{MIMEType: file.MediaType, Data: file.Data}})
				}
			}
		}
		// 连续同角色消息合并，保持资料摘录与当前提问顺序，并兼容原生会话格式。
		if len(contents) > 0 && contents[len(contents)-1].Role == role {
			contents[len(contents)-1].Parts = append(contents[len(contents)-1].Parts, parts...)
		} else {
			contents = append(contents, aiGeminiContent{Role: role, Parts: parts})
		}
	}
	body, err := json.Marshal(map[string]any{"systemInstruction": aiGeminiContent{Parts: []aiGeminiPart{{Text: instructions}}}, "contents": contents, "generationConfig": map[string]int{"maxOutputTokens": consts.AIChatMaxTokens}})
	if err != nil {
		return "", aiModelFailure(domainrepo.AIModelErrorInvalidRequest)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", aiModelFailure(domainrepo.AIModelErrorInvalidRequest)
	}
	request.Header.Set("x-goog-api-key", r.key)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := r.client.Do(request)
	if err != nil {
		return "", aiModelTransportFailure(ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", aiModelHTTPFailure(response.StatusCode)
	}
	data, err := readAIModelResponse(ctx, response.Body)
	if err != nil {
		return "", err
	}
	var result struct {
		Candidates []struct {
			Content      aiGeminiContent `json:"content"`
			FinishReason string          `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &result) != nil || (len(result.Error) > 0 && string(result.Error) != "null") || result.PromptFeedback.BlockReason != "" || len(result.Candidates) != 1 || result.Candidates[0].FinishReason != "STOP" {
		return "", aiModelFailure(domainrepo.AIModelErrorInvalidResponse)
	}
	var answer strings.Builder
	for _, part := range result.Candidates[0].Content.Parts {
		if !part.Thought {
			answer.WriteString(part.Text)
		}
	}
	return validateAIChatText(answer.String())
}
