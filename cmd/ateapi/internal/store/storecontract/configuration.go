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

package storecontract

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/cmd/ateapi/internal/store"
	"go.ate.dev/substrate/internal/resources"
)

func testConfiguration(t *testing.T, s store.Interface) {
	ctx := t.Context()
	c := s.Configurations()
	space := "producer"
	mustCreateAtespace(t, s, space)
	ref := &ateapi.ObjectRef{Atespace: space, Name: "rubric"}
	initial := &ateapi.Configuration{Metadata: &ateapi.ResourceMetadata{Atespace: space, Name: ref.Name}, Data: map[string]string{"rule": "first"}}
	first, err := c.WriteConfiguration(ctx, initial, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.WriteConfiguration(ctx, initial, true); !errors.Is(err, store.ErrAlreadyExists) {
		t.Fatalf("duplicate create: %v", err)
	}
	for _, scope := range []string{"", space} {
		page, err := c.ListConfigurations(ctx, scope, store.ListOptions{})
		if err != nil || len(page.Items) != 1 || !proto.Equal(first, page.Items[0]) {
			t.Fatalf("list %q: %v", scope, err)
		}
	}
	next := proto.CloneOf(first)
	next.Data["rule"] = "second"
	current, err := c.WriteConfiguration(ctx, next, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.WriteConfiguration(ctx, next, false); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("stale write: %v", err)
	}
	uid := first.Metadata.Uid
	opts := store.ListOptions{PageSize: 1}
	for _, expected := range []*ateapi.Configuration{first, current} {
		page, err := c.ListConfigurationRevisions(ctx, ref, uid, opts)
		if err != nil || len(page.Items) != 1 || page.Items[0] != expected.Metadata.Version {
			t.Fatalf("revision page: %v", err)
		}
		opts.PageToken = page.NextPageToken
	}
	if opts.PageToken != "" {
		t.Fatal("unexpected third page")
	}
	if _, err = c.DeleteConfiguration(ctx, ref, store.PreconditionFrom(current)); err != nil {
		t.Fatal(err)
	}
	old, err := c.GetConfiguration(ctx, ref, store.PreconditionFrom(first))
	if err != nil || !proto.Equal(first, old) {
		t.Fatalf("read after delete: %v", err)
	}
	if _, err = s.DeleteAtespace(ctx, space, store.Precondition{}); err != nil {
		t.Fatal(err)
	}
	mustCreateAtespace(t, s, space)
	if _, err = c.GetConfiguration(ctx, ref, store.PreconditionFrom(first)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("recreated atespace inherited data: %v", err)
	}
}

// Actor creation and the first binding either both succeed or neither does.
func testActorBinding(t *testing.T, s store.Interface) {
	ctx := t.Context()
	c := s.Configurations()
	mustCreateAtespace(t, s, "team")
	actor := newTestSuspendedActor("team", "case-a")
	ref := resources.ActorRefFromActor(actor)
	source := &ateapi.ObjectRef{Atespace: "team", Name: "tools"}
	cfg, err := c.WriteConfiguration(ctx, &ateapi.Configuration{Metadata: &ateapi.ResourceMetadata{Atespace: "team", Name: "tools"}, Data: map[string]string{"list": "inspect"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	input := &ateapi.ConfigurationReference{Configuration: source, Key: "list", ConfigurationUid: "stale", Version: cfg.Metadata.Version}
	binding := &ateapi.ConfigurationBinding{Items: []*ateapi.ConfigurationInput{{Key: "tools", Reference: input}}}
	if _, err := c.CreateConfiguredActor(ctx, actor, binding); !errors.Is(err, store.ErrUIDConflict) {
		t.Fatalf("stale source: %v", err)
	}
	if _, err := s.GetActor(ctx, ref); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("actor persisted on failed bind: %v", err)
	}
	input.ConfigurationUid = cfg.Metadata.Uid
	created, err := c.CreateConfiguredActor(ctx, actor, binding)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.GetBinding(ctx, ref.ToObjectRef())
	if err != nil || got.ActorUid != created.Metadata.Uid {
		t.Fatalf("binding: %v", err)
	}
	if _, err := c.SetBinding(ctx, created, binding, store.Precondition{}); !errors.Is(err, store.ErrAlreadyExists) {
		t.Fatalf("blind replacement: %v", err)
	}
	stale := proto.CloneOf(binding)
	stale.Items[0].Reference.ConfigurationUid = "stale"
	if _, err := c.SetBinding(ctx, created, stale, store.PreconditionFrom(got)); !errors.Is(err, store.ErrUIDConflict) {
		t.Fatalf("replace with stale source: %v", err)
	}
	if current, err := c.GetBinding(ctx, ref.ToObjectRef()); err != nil || !proto.Equal(current, got) {
		t.Fatalf("failed replacement changed the binding: %v", err)
	}
	if _, err := c.DeleteConfiguration(ctx, source, store.Precondition{}); !errors.Is(err, store.ErrFailedPrecondition) {
		t.Fatalf("deleted bound source: %v", err)
	}
	changed := &ateapi.ConfigurationBinding{Items: []*ateapi.ConfigurationInput{{Key: "tools", Inline: proto.String("local")}}}
	updated, err := c.SetBinding(ctx, created, changed, store.PreconditionFrom(got))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Metadata.Uid != got.Metadata.Uid || updated.Metadata.Version != got.Metadata.Version+1 {
		t.Fatal("replacement must keep the binding UID and advance its version")
	}
	if current, err := c.GetBinding(ctx, ref.ToObjectRef()); err != nil || !proto.Equal(current, updated) {
		t.Fatalf("reading replacement: %v", err)
	}
	if _, err = c.SetBinding(ctx, created, nil, store.PreconditionFrom(got)); !errors.Is(err, store.ErrVersionConflict) {
		t.Fatalf("stale clear: %v", err)
	}
	if _, err = c.DeleteConfiguration(ctx, source, store.Precondition{}); err != nil {
		t.Fatalf("replacement left a reference: %v", err)
	}
	cfg.Metadata = &ateapi.ResourceMetadata{Atespace: source.Atespace, Name: source.Name}
	cfg, err = c.WriteConfiguration(ctx, cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	input.ConfigurationUid = cfg.Metadata.Uid
	input.Version = cfg.Metadata.Version
	if _, err = c.SetBinding(ctx, created, nil, store.PreconditionFrom(updated)); err != nil {
		t.Fatal(err)
	}
	if _, err = c.GetBinding(ctx, ref.ToObjectRef()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("read after clear: %v", err)
	}
	rebound, err := c.SetBinding(ctx, created, binding, store.Precondition{})
	if err != nil {
		t.Fatal(err)
	}
	if rebound.Metadata.Uid == got.Metadata.Uid || rebound.Metadata.Version != 1 {
		t.Fatal("rebinding must start at version 1 with a new UID")
	}
	if _, err := c.SetBinding(ctx, created, nil, store.PreconditionFrom(got)); !errors.Is(err, store.ErrUIDConflict) {
		t.Fatalf("stale clear after rebinding: %v", err)
	}
	if _, err := c.SetBinding(ctx, created, nil, store.PreconditionFrom(rebound)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.DeleteConfiguration(ctx, source, store.Precondition{}); err != nil {
		t.Fatalf("clear left a reference: %v", err)
	}
}
