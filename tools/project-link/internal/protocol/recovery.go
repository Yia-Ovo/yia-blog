package protocol

type InputStatusReq struct {
	LinkID      string `json:"link_id"`
	RequestID   string `json:"request_id"`
	InstanceID  string `json:"instance_id"`
	SwitchEpoch uint64 `json:"switch_epoch"`
}
