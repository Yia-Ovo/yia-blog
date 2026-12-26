package dto

type AIProjectLinkInputStatusReq struct {
	LinkID      string `json:"link_id" binding:"required,min=16,max=64"`
	RequestID   string `json:"request_id" binding:"required,min=16,max=64"`
	InstanceID  string `json:"instance_id" binding:"required,min=16,max=64"`
	SwitchEpoch uint64 `json:"switch_epoch" binding:"required,min=1"`
}
