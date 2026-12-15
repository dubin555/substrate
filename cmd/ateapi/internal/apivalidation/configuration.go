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

package apivalidation

import (
	"context"

	"k8s.io/apimachinery/pkg/util/validation/field"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/internal/preview"
)

func ValidateCreateConfigurationRequest(ctx context.Context, gates *preview.Gates, req *ateapi.CreateConfigurationRequest) field.ErrorList {
	return Validate_CreateConfigurationRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func ValidateGetConfigurationRequest(ctx context.Context, gates *preview.Gates, req *ateapi.GetConfigurationRequest) field.ErrorList {
	return Validate_GetConfigurationRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func ValidateUpdateConfigurationRequest(ctx context.Context, gates *preview.Gates, req *ateapi.UpdateConfigurationRequest) field.ErrorList {
	return Validate_UpdateConfigurationRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func ValidateDeleteConfigurationRequest(ctx context.Context, gates *preview.Gates, req *ateapi.DeleteConfigurationRequest) field.ErrorList {
	return Validate_DeleteConfigurationRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func ValidateListConfigurationsRequest(ctx context.Context, gates *preview.Gates, req *ateapi.ListConfigurationsRequest) field.ErrorList {
	return Validate_ListConfigurationsRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func ValidateQueryConfigurationHistoryRequest(ctx context.Context, gates *preview.Gates, req *ateapi.QueryConfigurationHistoryRequest) field.ErrorList {
	return Validate_QueryConfigurationHistoryRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}
