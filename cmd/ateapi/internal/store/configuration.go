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

package store

import (
	"context"

	"go.ate.dev/substrate/api/ateapi/v1"
)

// ConfigurationStore keeps old revisions addressable by the original UID.
type ConfigurationStore interface {
	CreateConfiguredActor(context.Context, *ateapi.Actor, *ateapi.ConfigurationBinding) (*ateapi.Actor, error)
	GetBinding(context.Context, *ateapi.ObjectRef) (*ateapi.ConfigurationBinding, error)
	SetBinding(context.Context, *ateapi.Actor, *ateapi.ConfigurationBinding, Precondition) (*ateapi.ConfigurationBinding, error)

	WriteConfiguration(ctx context.Context, obj *ateapi.Configuration, create bool) (*ateapi.Configuration, error)
	GetConfiguration(ctx context.Context, ref *ateapi.ObjectRef, revision Precondition) (*ateapi.Configuration, error)
	DeleteConfiguration(ctx context.Context, ref *ateapi.ObjectRef, guard Precondition) (*ateapi.Configuration, error)
	ListConfigurations(ctx context.Context, space string, opts ListOptions) (ListResponse[*ateapi.Configuration], error)
	ListConfigurationRevisions(ctx context.Context, ref *ateapi.ObjectRef, uid string, opts ListOptions) (ListResponse[int64], error)
}
