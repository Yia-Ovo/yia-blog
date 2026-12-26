package service

import (
	"blog-server/domain/do"
	"context"
	"errors"
)

type AIProjectLinkInputStatusCommand struct {
	Token, LinkID, RequestID, InstanceID string
	SwitchEpoch                          uint64
}

var errProjectLinkInputReadOnly = errors.New("project link input receipt read completed")

// InputStatus authenticates the device and returns a read-only, exact input receipt.
func (s *AIProjectLinkAppService) InputStatus(ctx context.Context, cmd AIProjectLinkInputStatusCommand) (*do.ProjectLinkInput, error) {
	access, deviceID, err := s.authenticateDevice(ctx, cmd.Token)
	if err != nil {
		return nil, err
	}
	var result do.ProjectLinkInput
	err = s.repo.Update(ctx, access.AdminID, func(st *do.ProjectLinkState) error {
		input, err := s.domain.InputStatus(st, access, deviceID, cmd.LinkID, cmd.RequestID, cmd.InstanceID, cmd.SwitchEpoch)
		if err != nil {
			return err
		}
		result = *input
		return errProjectLinkInputReadOnly
	})
	if !errors.Is(err, errProjectLinkInputReadOnly) {
		return nil, projectLinkStorageError(err)
	}
	return &result, nil
}
