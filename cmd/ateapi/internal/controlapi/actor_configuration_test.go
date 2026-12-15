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
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/cmd/ateapi/internal/store"
	"go.ate.dev/substrate/internal/apierror"
	"go.ate.dev/substrate/internal/preview"
	"go.ate.dev/substrate/internal/resources"
)

// A replacement template must still provide the actor's settings volume.
// A template with that volume cannot be used to create a tag.
func TestActorProjectionTemplateReplacement(t *testing.T) {
	ctx := t.Context()
	db := newTestPersistence(t)
	w := newTestActorWorkflow(t, db, "team-a", "replacement")
	w.gates = preview.NewForTest(t, string(preview.GateActorConfiguration))
	tmpl, err := db.GetActorTemplate(ctx, resources.ActorTemplateRef{Atespace: "team-a", Name: "replacement"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := db.Configurations().CreateConfiguredActor(ctx, &ateapi.Actor{Metadata: &ateapi.ResourceMetadata{Atespace: "team-a", Name: "case"}, ActorTemplate: resources.ActorTemplateRefFromActorTemplate(tmpl).ToObjectRef(), Status: &ateapi.ActorStatus{State: ateapi.ActorState_ACTOR_STATE_SUSPENDED}}, &ateapi.ConfigurationBinding{Items: []*ateapi.ConfigurationInput{{Key: "task", Inline: proto.String("local")}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.actorProjection(ctx, a, tmpl); apierror.Code(err) != codes.FailedPrecondition {
		t.Fatalf("template missing projection: %v", err)
	}
	cfg := &ateapi.ActorConfigDataSource{Items: []*ateapi.ActorConfigItem{{Key: "task", Path: "file"}}}
	_, err = db.UpdateActorTemplate(ctx, resources.ActorTemplateRefFromActorTemplate(tmpl), store.PreconditionFrom(tmpl), func(t *ateapi.ActorTemplate) error {
		t.Volumes = []*ateapi.Volume{{Name: "inputs", SystemInfo: &ateapi.SystemInfoVolumeSource{DataSources: []*ateapi.SystemInfoDataSource{{ActorConfig: cfg}}}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.loadActorForTag(ctx, resources.ActorRefFromActor(a)); apierror.Code(err) != codes.FailedPrecondition {
		t.Fatalf("tagging actor-specific settings: %v", err)
	}
}
