package service

import (
	appresult "blog-server/app/result"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"fmt"
	"time"
)

func (s *aiBridgeUseCases) bridgeOwner(ctx context.Context, id uint64) (do.AIAccess, uint64, error) {
	if !s.enabled || s.bridge == nil {
		return do.AIAccess{}, 0, common.ServerErr.WithMsg("电脑同步尚未配置。")
	}
	return s.domain.BridgeAccess(ctx, id)
}

func (s *aiBridgeUseCases) Bridge(ctx context.Context, id uint64) (*appresult.AIBridgeView, error) {
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	activeImports, err := s.activeImportIDs(ctx, a)
	if err != nil {
		return nil, err
	}
	v := &appresult.AIBridgeView{ThreadIDs: []string{}, Jobs: []appresult.AIBridgeJob{}}
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthorizeBridge(st, a); err != nil {
			return err
		}
		if err := s.pruneBridgeAttachments(ctx, st, a, time.Now()); err != nil {
			return err
		}
		if err := s.reconcileBridgeAPIResults(ctx, a, st); err != nil {
			return err
		}
		s.domain.ExpireBridge(st, time.Now())
		d := st.Device
		if d.TokenVersion == version {
			v.DeviceID = d.ID
			v.DeviceName = d.Name
			v.LastSeen = d.LastSeen
			v.Online = d.ID != "" && time.Since(d.LastSeen) < consts.AIBridgeOnlineDuration
			v.ThreadIDs, err = s.domain.ActiveBridgeThreadIDs(st, a, activeImports)
			if err != nil {
				return err
			}
		}
		for _, j := range st.Jobs {
			v.Jobs = append(v.Jobs, appresult.AIBridgeJobFromDO(j))
		}
		filesEnabled, err := s.domain.BridgeAttachmentsEnabled(st, a, version)
		if err != nil {
			return err
		}
		v.FilesEnabled = s.bridgeFiles != nil && filesEnabled
		return nil
	})
	return v, aiStorageError(err)
}

func (s *aiBridgeUseCases) PairBridge(ctx context.Context, id uint64) (*appresult.AIBridgePair, error) {
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	r, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	code := fmt.Sprintf("%d.%s", id, r)
	now := time.Now()
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error { return s.domain.PairBridge(st, a, bridgeHash(code), version, now) })
	return &appresult.AIBridgePair{Code: code, ExpiresAt: now.Add(consts.AIBridgePairDuration)}, aiStorageError(err)
}

func (s *aiBridgeUseCases) RevokeBridge(ctx context.Context, id uint64) error {
	a, _, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return err
	}
	return aiStorageError(s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error { return s.domain.RevokeBridge(st, a, time.Now()) }))
}

func (s *aiBridgeUseCases) RegisterBridge(ctx context.Context, code, name string) (*appresult.AIBridgeRegistration, error) {
	id, _, err := bridgeCredentialID(code, 2)
	if err != nil {
		return nil, err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	device, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	secret, err := bridgeRandom()
	if err != nil {
		return nil, common.ServerErr
	}
	token := fmt.Sprintf("%d.%s.%s", id, device, secret)
	err = s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		return s.domain.RegisterBridge(st, a, bridgeHash(code), device, name, bridgeHash(token), version, time.Now())
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	return &appresult.AIBridgeRegistration{DeviceID: device, Token: token}, nil
}

func (s *aiBridgeUseCases) bridgeDevice(ctx context.Context, token string, change func(*do.AIBridgeState, do.AIAccess) error) error {
	id, v, err := bridgeCredentialID(token, 3)
	if err != nil {
		return err
	}
	a, version, err := s.bridgeOwner(ctx, id)
	if err != nil {
		return err
	}
	return aiStorageError(s.bridge.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := s.domain.AuthenticateBridge(st, a, v[1], bridgeHash(token), version); err != nil {
			return err
		}
		if err := s.pruneBridgeAttachments(ctx, st, a, time.Now()); err != nil {
			return err
		}
		st.Device.LastSeen = time.Now()
		return change(st, a)
	}))
}
