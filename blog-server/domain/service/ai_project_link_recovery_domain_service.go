package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
)

// InputStatus enforces owner, device, instance, epoch and exact request identity.
func (s *AIProjectLinkDomainService) InputStatus(st *do.ProjectLinkState, access do.AIAccess, deviceID, linkID, requestID, instanceID string, epoch uint64) (*do.ProjectLinkInput, error) {
	if err := s.AuthorizeState(st, access); err != nil {
		return nil, err
	}
	if deviceID == "" || !isValidProjectLinkID(linkID) || !isValidProjectLinkID(requestID) || !isValidProjectLinkID(instanceID) || epoch == 0 {
		return nil, common.ParamErr
	}
	i := findLinkIndex(st, linkID)
	if i < 0 {
		return nil, common.ParamErr
	}
	link := st.Links[i]
	if link.AdminID != access.AdminID || link.DeviceID != deviceID || link.InstanceID != instanceID || link.SwitchEpoch != epoch {
		return nil, common.PermissionErr
	}
	i = findInputIndex(st, linkID, requestID)
	if i < 0 {
		return nil, common.ParamErr
	}
	input := &st.Inputs[i]
	if input.AdminID != access.AdminID || input.SwitchEpoch != epoch {
		return nil, common.PermissionErr
	}
	return input, nil
}

func ensureTerminalInputAdmission(st *do.ProjectLinkState, link *do.ProjectLink, status string) error {
	if firstUnreviewedUncertainInputID(st, link.LinkID) != "" || link.WriterState == consts.AIProjectLinkWriterUncertain {
		return common.Errno{Code: 409, Msg: "存在结果待核对的输入，禁止新增终端执行。"}
	}
	if findActiveHandoffIndex(st, link.LinkID) >= 0 || link.WriterState == consts.AIProjectLinkWriterStopping || link.WriterState == consts.AIProjectLinkWriterHandedOff || link.WriterState == consts.AIProjectLinkWriterOffline {
		return common.Errno{Code: 409, Msg: "当前写者状态不允许新增终端输入。"}
	}
	pending := 0
	for _, input := range st.Inputs {
		if input.LinkID != link.LinkID || input.SwitchEpoch != link.SwitchEpoch {
			continue
		}
		if input.Status == consts.AIProjectLinkInputQueued || input.Status == consts.AIProjectLinkInputClaimed || input.Status == consts.AIProjectLinkInputRunning {
			pending++
			if status == consts.AIProjectLinkInputRunning {
				return common.Errno{Code: 409, Msg: "前序输入尚未结束，请通过统一队列执行。"}
			}
		}
	}
	if status == consts.AIProjectLinkInputQueued && pending >= consts.AIProjectLinkMaxPendingPerLink {
		return common.Errno{Code: 409, Msg: "待处理输入队列已满。"}
	}
	return nil
}
