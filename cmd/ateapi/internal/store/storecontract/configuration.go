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
