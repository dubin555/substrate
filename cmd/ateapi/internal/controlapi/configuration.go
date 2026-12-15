// Copyright 2026 The Agent Substrate Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package controlapi

import (
	"context"
	"errors"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/cmd/ateapi/internal/apivalidation"
	"go.ate.dev/substrate/cmd/ateapi/internal/store"
	"go.ate.dev/substrate/internal/apierror"
	"go.ate.dev/substrate/internal/resources"
)

func configError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return apierror.NotFound("configuration resource not found").WithCause(err)
	case errors.Is(err, store.ErrAlreadyExists):
		return apierror.AlreadyExists("configuration resource already exists").WithCause(err)
	case errors.Is(err, store.ErrFailedPrecondition):
		return apierror.FailedPrecondition("missing atespace or configuration in use").WithCause(err)
	case errors.Is(err, store.ErrUIDConflict), errors.Is(err, store.ErrVersionConflict):
		return apierror.Aborted("stale configuration reference or version").WithCause(err)
	case errors.Is(err, store.ErrPreconditionRequired):
		return apierror.InvalidArgument("both uid and version are required")
	default:
		return err
	}
}

func (s *RPCService) writeConfiguration(ctx context.Context, obj *ateapi.Configuration, create bool) (*ateapi.Configuration, error) {
	size := 0
	for _, value := range obj.Data {
		size += len(value)
	}
	if size > 16<<10 {
		return nil, apierror.InvalidArgument("configuration exceeds 16 KiB")
	}
	stored, err := s.impl.Configurations().WriteConfiguration(ctx, obj, create)
	if err != nil {
		return nil, configError(err)
	}
	return stored, nil
}

func (s *RPCService) CreateConfiguration(ctx context.Context, req *ateapi.CreateConfigurationRequest) (*ateapi.Configuration, error) {
	if obj := req.GetConfiguration(); obj != nil {
		scrubResourceMetadataForCreate(obj.Metadata)
	}
	if errs := apivalidation.ValidateCreateConfigurationRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	return s.writeConfiguration(ctx, req.Configuration, true)
}

func (s *RPCService) GetConfiguration(ctx context.Context, req *ateapi.GetConfigurationRequest) (*ateapi.Configuration, error) {
	if errs := apivalidation.ValidateGetConfigurationRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	key := req.Configuration
	stored, err := s.impl.Configurations().GetConfiguration(ctx, key, store.Precondition{})
	if err != nil {
		return nil, configError(err)
	}
	return stored, nil
}

func (s *RPCService) UpdateConfiguration(ctx context.Context, req *ateapi.UpdateConfigurationRequest) (*ateapi.Configuration, error) {
	if obj := req.GetConfiguration(); obj != nil {
		scrubResourceMetadataForUpdate(obj.Metadata)
	}
	if errs := apivalidation.ValidateUpdateConfigurationRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	return s.writeConfiguration(ctx, req.Configuration, false)
}

func (s *RPCService) DeleteConfiguration(ctx context.Context, req *ateapi.DeleteConfigurationRequest) (*ateapi.Configuration, error) {
	if errs := apivalidation.ValidateDeleteConfigurationRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	key := req.Configuration
	stored, err := s.impl.Configurations().DeleteConfiguration(ctx, key, toPreconditions(req.Options))
	if err != nil {
		return nil, configError(err)
	}
	return stored, nil
}

func (s *RPCService) ListConfigurations(ctx context.Context, req *ateapi.ListConfigurationsRequest) (*ateapi.ListConfigurationsResponse, error) {
	if errs := apivalidation.ValidateListConfigurationsRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	list, err := s.impl.Configurations().ListConfigurations(ctx, req.Atespace, toStoreListOptions(req.Options))
	if err != nil {
		return nil, mapListError(err)
	}
	return &ateapi.ListConfigurationsResponse{Configurations: list.Items, NextPageToken: list.NextPageToken}, nil
}

func (s *RPCService) QueryConfigurationHistory(ctx context.Context, req *ateapi.QueryConfigurationHistoryRequest) (*ateapi.QueryConfigurationHistoryResponse, error) {
	if errs := apivalidation.ValidateQueryConfigurationHistoryRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	key := req.Configuration
	c := s.impl.Configurations()
	if req.Version != nil {
		if req.Options != nil {
			return nil, apierror.InvalidArgument("pagination only applies to revision discovery")
		}
		obj, err := c.GetConfiguration(ctx, key, store.Precondition{UID: req.ConfigurationUid, Version: req.GetVersion()})
		if err != nil {
			return nil, configError(err)
		}
		return &ateapi.QueryConfigurationHistoryResponse{Configuration: obj}, nil
	}
	list, err := c.ListConfigurationRevisions(ctx, key, req.ConfigurationUid, toStoreListOptions(req.Options))
	if err != nil {
		return nil, mapListError(err)
	}
	return &ateapi.QueryConfigurationHistoryResponse{Versions: list.Items, NextPageToken: list.NextPageToken}, nil
}
