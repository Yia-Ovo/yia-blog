package service

import (
	"blog-server/common"
	"fmt"
)

// acquireStudy 串行化同一主题的生成和设备保存；上限固定，不持锁执行仓储或网络调用。
func (s *AIAppService) acquireStudy(adminID uint64, studyID string) (string, error) {
	if studyID == "" {
		return "", nil
	}
	key := fmt.Sprintf("%d/%s", adminID, studyID)
	s.studyMu.Lock()
	defer s.studyMu.Unlock()
	if s.studyInFlight == nil {
		s.studyInFlight = map[string]struct{}{}
	}
	if _, active := s.studyInFlight[key]; active || len(s.studyInFlight) >= 64 {
		return "", common.Errno{Code: 429, Msg: "同一训练主题正在回答或保存，请完成后重试。"}
	}
	s.studyInFlight[key] = struct{}{}
	return key, nil
}

func (s *AIAppService) releaseStudy(key string) {
	if key == "" {
		return
	}
	s.studyMu.Lock()
	delete(s.studyInFlight, key)
	s.studyMu.Unlock()
}
