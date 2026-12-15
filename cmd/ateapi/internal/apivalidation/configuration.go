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
	"go.ate.dev/substrate/internal/actorconfig"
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

func ValidateConfigureActorRequest(ctx context.Context, gates *preview.Gates, req *ateapi.ConfigureActorRequest) field.ErrorList {
	return Validate_ConfigureActorRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func ValidateInspectActorConfigurationRequest(ctx context.Context, gates *preview.Gates, req *ateapi.InspectActorConfigurationRequest) field.ErrorList {
	return Validate_InspectActorConfigurationRequest(ctx, MakeCreateOp(ctx, gates), nil, req, nil)
}

func Projection(t *ateapi.ActorTemplate) (string, *ateapi.ActorConfigDataSource) {
	for _, v := range t.GetVolumes() {
		for _, d := range v.GetSystemInfo().GetDataSources() {
			if d.GetActorConfig() != nil {
				return v.GetName(), d.GetActorConfig()
			}
		}
	}
	return "", nil
}

func validateConfigurationTemplate(path *field.Path, t *ateapi.ActorTemplate) field.ErrorList {
	name, source := Projection(t)
	if source == nil {
		return nil
	}
	if t.GetSnapshotConfig().GetGoldenSnapshotConfig().GetMode() != ateapi.GoldenSnapshotMode_GOLDEN_SNAPSHOT_MODE_DISABLED {
		return field.ErrorList{field.Forbidden(path.Child("snapshot_config", "golden_snapshot_config"), "actor configuration requires golden snapshots disabled")}
	}
	for _, v := range t.Volumes {
		sources := v.GetSystemInfo().GetDataSources()
		for _, d := range sources {
			if d.GetActorConfig() != nil && (len(sources) != 1 || d.ActorConfig != source) {
				return field.ErrorList{field.Forbidden(path.Child("volumes"), "use one dedicated actor configuration volume")}
			}
		}
	}
	files := make(map[string]string, len(source.Items))
	for _, item := range source.Items {
		if _, ok := files[item.GetPath()]; ok {
			return field.ErrorList{field.Duplicate(path.Child("volumes"), item.GetPath())}
		}
		files[item.GetPath()] = ""
	}
	if err := actorconfig.ValidateFiles(files); err != nil {
		return field.ErrorList{field.Invalid(path.Child("volumes"), field.OmitValueType{}, err.Error())}
	}
	for _, container := range t.Containers {
		for _, mount := range container.GetVolumeMounts() {
			if mount.GetName() == name {
				return nil
			}
		}
	}
	return field.ErrorList{field.Required(path.Child("containers"), "mount the actor configuration volume")}
}
