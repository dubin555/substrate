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

package atepg

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/cmd/ateapi/internal/store"
	"go.ate.dev/substrate/internal/resources"
)

func (p *Persistence) CreateConfiguredActor(ctx context.Context, a *ateapi.Actor, b *ateapi.ConfigurationBinding) (*ateapi.Actor, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	actor, err := createActor(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	if _, err := writeBinding(ctx, tx, actor, b, nil); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return actor, nil
}

func (p *Persistence) GetBinding(ctx context.Context, ref *ateapi.ObjectRef) (*ateapi.ConfigurationBinding, error) {
	return binding(ctx, p.pool, ref)
}

func binding(ctx context.Context, q querier, ref *ateapi.ObjectRef) (*ateapi.ConfigurationBinding, error) {
	var data []byte
	err := q.QueryRow(ctx, `
		SELECT proto FROM actor_configuration_bindings
		WHERE atespace = $1 AND actor_name = $2`, ref.Atespace, ref.Name).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	b := &ateapi.ConfigurationBinding{}
	if err = unmarshalStored(data, b); err != nil {
		return nil, err
	}
	return b, nil
}

// SetBinding locks the actor row so all writers check the same current
// binding before changing it. A nil binding clears it and its references.
func (p *Persistence) SetBinding(ctx context.Context, a *ateapi.Actor, b *ateapi.ConfigurationBinding, guard store.Precondition) (*ateapi.ConfigurationBinding, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	ref := resources.ActorRefFromActor(a).ToObjectRef()
	var version int64
	err = tx.QueryRow(ctx, `
        SELECT version FROM actors WHERE atespace=$1 AND name=$2 AND uid=$3 FOR UPDATE`,
		ref.Atespace, ref.Name, a.Metadata.Uid).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrUIDConflict
	}
	if err != nil {
		return nil, err
	}
	if version != a.Metadata.Version {
		return nil, store.ErrVersionConflict
	}
	var old *ateapi.ResourceMetadata
	if guard != (store.Precondition{}) || b == nil {
		if err = guard.ValidateRequired(); err != nil {
			return nil, err
		}
		existing, err := binding(ctx, tx, ref)
		if err != nil {
			return nil, err
		}
		if err = guard.Check(existing.Metadata); err != nil {
			return nil, err
		}
		old = existing.Metadata
	}
	if b == nil {
		_, err = tx.Exec(ctx, `
			DELETE FROM actor_configuration_bindings
			WHERE atespace = $1 AND actor_name = $2`, ref.Atespace, ref.Name)
	} else {
		b, err = writeBinding(ctx, tx, a, b, old)
	}
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return b, nil
}

func writeBinding(ctx context.Context, tx pgx.Tx, a *ateapi.Actor, b *ateapi.ConfigurationBinding, previous *ateapi.ResourceMetadata) (*ateapi.ConfigurationBinding, error) {
	b = proto.CloneOf(b)
	md := a.Metadata
	b.ActorUid = md.Uid
	if previous == nil {
		b.Metadata = &ateapi.ResourceMetadata{Atespace: md.Atespace, Name: resources.SingletonName}
		setCreateMetadata(b.Metadata)
	} else {
		b.Metadata = setUpdateMetadata(previous)
	}
	data, err := proto.Marshal(b)
	if err != nil {
		return nil, err
	}
	if previous == nil {
		_, err = tx.Exec(ctx, `
			INSERT INTO actor_configuration_bindings (atespace, actor_name, proto)
			VALUES ($1, $2, $3)`, md.Atespace, md.Name, data)
		if isUniqueViolation(err) {
			return nil, store.ErrAlreadyExists
		}
	} else {
		if _, err := tx.Exec(ctx, `
			DELETE FROM configuration_references
			WHERE atespace = $1 AND actor_name = $2`, md.Atespace, md.Name); err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
			UPDATE actor_configuration_bindings SET proto = $3
			WHERE atespace = $1 AND actor_name = $2`, md.Atespace, md.Name, data)
	}
	if err != nil {
		return nil, err
	}
	// Guard name reuse after the control API resolved the immutable data.
	for _, item := range b.Items {
		r := item.Reference
		if r == nil {
			continue
		}
		var uid string
		err = tx.QueryRow(ctx, `
        SELECT uid FROM configuration_heads WHERE atespace=$1 AND name=$2 FOR KEY SHARE`, md.Atespace, r.Configuration.Name).Scan(&uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, store.ErrFailedPrecondition
		}
		if err != nil {
			return nil, err
		}
		if uid != r.ConfigurationUid || md.Atespace != r.Configuration.Atespace {
			return nil, store.ErrUIDConflict
		}
		if _, err = tx.Exec(ctx, `
        INSERT INTO configuration_references(atespace,actor_name,source_name)
        VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, md.Atespace, md.Name, r.Configuration.Name); err != nil {
			return nil, err
		}
	}
	return b, nil
}
