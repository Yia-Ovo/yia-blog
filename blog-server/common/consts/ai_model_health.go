package consts

import "time"

const (
	AIModelHealthChannelCount      = 4
	AIModelHealthMaxChannels       = 32
	AIModelHealthFailureThreshold  = 2
	AIModelHealthMaxFailures       = 5
	AIModelHealthyFirstTextTimeout = 40 * time.Second
	AIModelSuspectFirstTextTimeout = 10 * time.Second
	AIModelHealthCooldownBase      = 30 * time.Second
	AIModelHealthCooldownMax       = 4 * time.Minute
)
