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
	"go.ate.dev/substrate/internal/actorconfig"
	"go.ate.dev/substrate/internal/apierror"
	"go.ate.dev/substrate/internal/preview"
	"go.ate.dev/substrate/internal/proto/ateletpb"
	"go.ate.dev/substrate/internal/resources"
)

func scrubBinding(b *ateapi.ConfigurationBinding) {
	if b != nil {
		b.ActorUid = ""
		b.Metadata = nil
	}
}

// Resolve only immutable revisions. Resume holds the actor lease, so a
// replacement cannot race the handoff to atelet.
func resolveInputs(ctx context.Context, c store.ConfigurationStore, space string, t *ateapi.ActorTemplate, b *ateapi.ConfigurationBinding) (*ateletpb.ConfigurationProjection, error) {
	volume, src := apivalidation.Projection(t)
	if src == nil || len(src.Items) != len(b.GetItems()) {
		return nil, apierror.InvalidArgument("supply one input per declared key")
	}
	paths := make(map[string]string, len(src.Items))
	for _, item := range src.Items {
		paths[item.Key] = item.Path
	}
	files := make(map[string]string, len(paths))
	for _, input := range b.Items {
		path, ok := paths[input.Key]
		if !ok {
			return nil, apierror.InvalidArgument("unknown configuration key")
		}
		delete(paths, input.Key)
		if r := input.Reference; r != nil {
			if r.Configuration.Atespace != space {
				return nil, apierror.PermissionDenied("configuration must be in the actor's atespace")
			}
			source, err := c.GetConfiguration(ctx, r.Configuration, store.Precondition{UID: r.ConfigurationUid, Version: r.Version})
			if err != nil {
				return nil, configError(err)
			}
			value, ok := source.Data[r.Key]
			if !ok {
				return nil, apierror.FailedPrecondition("configuration has no such key")
			}
			files[path] = value
		} else {
			files[path] = input.GetInline()
		}
	}
	if err := actorconfig.ValidateFiles(files); err != nil {
		return nil, apierror.InvalidArgument("%v", err)
	}
	return &ateletpb.ConfigurationProjection{Volume: volume, Files: files}, nil
}

func (w *ActorWorkflow) actorProjection(ctx context.Context, a *ateapi.Actor, t *ateapi.ActorTemplate) (*ateletpb.ConfigurationProjection, error) {
	_, src := apivalidation.Projection(t)
	if !w.gates.IsEnabled(preview.GateActorConfiguration) {
		if src != nil {
			return nil, apierror.FailedPrecondition("ActorConfiguration is disabled")
		}
		return nil, nil
	}
	// A deleted template can be recreated under the same name without
	// the mount. Do not silently start an actor without its bound inputs.
	c := w.store.Configurations()
	b, err := c.GetBinding(ctx, resources.ActorRefFromActor(a).ToObjectRef())
	if src == nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return nil, apierror.FailedPrecondition("bound settings require an actorConfig volume")
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, apierror.FailedPrecondition("missing actor configuration")
	}
	if err != nil {
		return nil, err
	}
	if b.ActorUid != a.Metadata.Uid {
		return nil, configError(store.ErrUIDConflict)
	}
	return resolveInputs(ctx, c, a.Metadata.Atespace, t, b)
}

func (s *RPCService) InspectActorConfiguration(ctx context.Context, req *ateapi.InspectActorConfigurationRequest) (*ateapi.InspectActorConfigurationResponse, error) {
	if errs := apivalidation.ValidateInspectActorConfigurationRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	b, err := s.impl.Configurations().GetBinding(ctx, req.Actor)
	if err != nil {
		return nil, configError(err)
	}
	return &ateapi.InspectActorConfigurationResponse{Binding: b}, nil
}

func (s *RPCService) ConfigureActor(ctx context.Context, req *ateapi.ConfigureActorRequest) (*ateapi.ConfigureActorResponse, error) {
	scrubBinding(req.GetBinding())
	if errs := apivalidation.ValidateConfigureActorRequest(ctx, s.gates, req); len(errs) > 0 {
		return nil, resources.ToAPIError(errs)
	}
	if req.Clear != nil && !req.GetClear() {
		return nil, apierror.InvalidArgument("clear must be true when specified")
	}
	guard := store.Precondition{UID: req.Options.BindingUid, Version: req.Options.BindingVersion}
	if guard != (store.Precondition{}) || req.GetClear() {
		if err := guard.ValidateRequired(); err != nil {
			return nil, configError(err)
		}
	}
	ref := resources.ActorRefFromObjectRef(req.Actor)
	ctx, lease, err := acquireLease(ctx, s.impl, actorLeaseKey(ref), "actor")
	if err != nil {
		return nil, err
	}
	defer lease.Close()
	a, err := s.impl.GetActor(ctx, ref)
	if err != nil {
		return nil, configError(err)
	}
	if a.Metadata.Uid != req.Options.ActorUid {
		return nil, configError(store.ErrUIDConflict)
	}
	if a.Metadata.DeleteTime != nil || a.GetStatus().GetState() != ateapi.ActorState_ACTOR_STATE_SUSPENDED {
		return nil, apierror.FailedPrecondition("actor must be suspended")
	}
	// A process restored from memory may still have the old settings cached.
	for _, snap := range a.Status.Snapshots {
		if snap.Fidelity == ateapi.SnapshotFidelity_SNAPSHOT_FIDELITY_MEMORY {
			return nil, apierror.FailedPrecondition("cannot change configuration with a retained memory snapshot")
		}
	}
	c := s.impl.Configurations()
	if !req.GetClear() {
		tmpl, err := resolveActorTemplate(ctx, s.impl, a)
		if err != nil {
			return nil, err
		}
		if _, err = resolveInputs(ctx, c, ref.Atespace, tmpl, req.Binding); err != nil {
			return nil, err
		}
	}
	b, err := c.SetBinding(ctx, a, req.Binding, guard)
	if err != nil {
		return nil, configError(err)
	}
	return &ateapi.ConfigureActorResponse{Binding: b}, nil
}
