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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.ate.dev/substrate/api/ateapi/v1"
	"go.ate.dev/substrate/cmd/ateapi/internal/store"
)

func (p *Persistence) Configurations() store.ConfigurationStore { return p }

func (p *Persistence) GetConfiguration(ctx context.Context, ref *ateapi.ObjectRef, revision store.Precondition) (*ateapi.Configuration, error) {
	return readConfiguration(ctx, p.pool, ref, revision)
}

func readConfiguration(ctx context.Context, q querier, ref *ateapi.ObjectRef, revision store.Precondition) (*ateapi.Configuration, error) {
	var data []byte
	var err error
	if revision.Version > 0 {
		err = q.QueryRow(ctx, `
		SELECT r.proto FROM configuration_revisions r
		JOIN atespaces a ON a.name=r.atespace AND a.uid=r.atespace_uid
		WHERE r.atespace=$1 AND r.name=$2 AND r.uid=$3 AND r.version=$4`,
			ref.Atespace, ref.Name, revision.UID, revision.Version).Scan(&data)
	} else {
		err = q.QueryRow(ctx, `
		SELECT r.proto FROM configuration_heads h
		JOIN configuration_revisions r USING(atespace,name,uid,version)
		WHERE h.atespace=$1 AND h.name=$2`, ref.Atespace, ref.Name).Scan(&data)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	obj := &ateapi.Configuration{}
	if err := unmarshalStored(data, obj); err != nil {
		return nil, err
	}
	if err := revision.Check(obj.Metadata); err != nil {
		return nil, err
	}
	return obj, nil
}

func (p *Persistence) WriteConfiguration(ctx context.Context, obj *ateapi.Configuration, create bool) (*ateapi.Configuration, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	obj = proto.CloneOf(obj)
	md := obj.Metadata
	if create {
		setCreateMetadata(md)
	} else {
		guard := store.PreconditionFrom(obj)
		if err := guard.ValidateRequired(); err != nil {
			return nil, err
		}
		current, err := readConfiguration(ctx, tx, &ateapi.ObjectRef{Atespace: md.Atespace, Name: md.Name}, store.Precondition{UID: guard.UID})
		if err != nil {
			return nil, err
		}
		if err = guard.Check(current.Metadata); err != nil {
			return nil, err
		}
		obj.Metadata = setUpdateMetadata(current.Metadata)
	}
	data, err := proto.Marshal(obj)
	if err != nil {
		return nil, err
	}
	m := obj.Metadata
	inserted, err := tx.Exec(ctx, `
		INSERT INTO configuration_revisions (atespace,atespace_uid,name,uid,version,proto)
		SELECT name,uid,$2,$3,$4,$5 FROM atespaces WHERE name=$1 FOR KEY SHARE`,
		m.Atespace, m.Name, m.Uid, m.Version, data)
	if isUniqueViolation(err) {
		return nil, store.ErrVersionConflict
	}
	if err != nil {
		return nil, err
	}
	if inserted.RowsAffected() != 1 {
		return nil, store.ErrFailedPrecondition
	}
	if create {
		_, err = tx.Exec(ctx, `
		INSERT INTO configuration_heads (atespace,name,uid,version)
		VALUES ($1,$2,$3,$4)`, m.Atespace, m.Name, m.Uid, m.Version)
		if isUniqueViolation(err) {
			return nil, store.ErrAlreadyExists
		}
		if err != nil {
			return nil, err
		}
	} else {
		updated, err := tx.Exec(ctx, `
		UPDATE configuration_heads SET version=$4
		WHERE atespace=$1 AND name=$2 AND uid=$3 AND version=$5`,
			m.Atespace, m.Name, m.Uid, m.Version, md.Version)
		if err != nil {
			return nil, err
		}
		if updated.RowsAffected() != 1 {
			return nil, store.ErrVersionConflict
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return obj, nil
}

func (p *Persistence) DeleteConfiguration(ctx context.Context, ref *ateapi.ObjectRef, guard store.Precondition) (*ateapi.Configuration, error) {
	obj, err := p.GetConfiguration(ctx, ref, store.Precondition{})
	if err != nil {
		return nil, err
	}
	if err = guard.Check(obj.Metadata); err != nil {
		return nil, err
	}
	removed, err := p.pool.Exec(ctx, `
		DELETE FROM configuration_heads WHERE atespace=$1 AND name=$2 AND uid=$3 AND version=$4`,
		ref.Atespace, ref.Name, obj.Metadata.Uid, obj.Metadata.Version)
	if isForeignKeyViolation(err) {
		return nil, store.ErrFailedPrecondition
	}
	if err != nil {
		return nil, err
	}
	if removed.RowsAffected() != 1 {
		return nil, store.ErrVersionConflict
	}
	obj.Metadata.DeleteTime = timestamppb.Now()
	return obj, nil
}

func (p *Persistence) ListConfigurations(ctx context.Context, space string, opts store.ListOptions) (page store.ListResponse[*ateapi.Configuration], err error) {
	opts, err = store.NormalizeListOptions(opts)
	if err != nil {
		return page, err
	}
	// Leave room for metadata and map keys under gRPC's default 4 MiB limit.
	opts.PageSize = min(opts.PageSize, 200)
	parts := 2
	if space != "" {
		parts = 1
	}
	tok, err := decodePageToken(opts.PageToken, "config", space, parts)
	if err != nil {
		return page, err
	}
	var lastSpace, lastName string
	if len(tok.Last) > 0 {
		lastName = tok.Last[parts-1]
		if space == "" {
			lastSpace = tok.Last[0]
		}
	}
	var rows pgx.Rows
	if space != "" {
		rows, err = p.pool.Query(ctx, `
			SELECT r.proto FROM configuration_heads h
			JOIN configuration_revisions r USING(atespace,name,uid,version)
			WHERE h.atespace=$1 AND h.name>$2
			ORDER BY h.name LIMIT $3`, space, lastName, int64(opts.PageSize)+1)
	} else {
		rows, err = p.pool.Query(ctx, `
			SELECT r.proto FROM configuration_heads h
			JOIN configuration_revisions r USING(atespace,name,uid,version)
			WHERE (h.atespace,h.name)>($1,$2)
			ORDER BY h.atespace,h.name LIMIT $3`, lastSpace, lastName, int64(opts.PageSize)+1)
	}
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Items) == int(opts.PageSize) {
			m := page.Items[len(page.Items)-1].Metadata
			last := []string{m.Atespace, m.Name}
			page.NextPageToken = encodePageToken("config", space, last[2-parts:])
			break
		}
		var buf []byte
		if err = rows.Scan(&buf); err != nil {
			return page, err
		}
		item := &ateapi.Configuration{}
		if err = unmarshalStored(buf, item); err != nil {
			return page, err
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}

func (p *Persistence) ListConfigurationRevisions(ctx context.Context, k *ateapi.ObjectRef, uid string, opts store.ListOptions) (page store.ListResponse[int64], err error) {
	opts, err = store.NormalizeListOptions(opts)
	if err != nil {
		return page, err
	}
	// The full names and UID can exceed the page token's 256 character limit.
	sum := sha256.Sum256([]byte(k.Atespace + "/" + k.Name + "/" + uid))
	scope := hex.EncodeToString(sum[:])
	token, err := decodePageToken(opts.PageToken, "configuration-revision", scope, 1)
	if err != nil {
		return page, err
	}
	var last int64
	if len(token.Last) > 0 {
		last, err = strconv.ParseInt(token.Last[0], 10, 64)
		if err != nil {
			return page, store.ErrInvalidPageToken
		}
	}
	rows, err := p.pool.Query(ctx, `
		SELECT r.version FROM configuration_revisions r
		JOIN atespaces a ON a.name=r.atespace AND a.uid=r.atespace_uid
		WHERE r.atespace=$1 AND r.name=$2 AND r.uid=$3 AND r.version>$4 ORDER BY r.version LIMIT $5`, k.Atespace, k.Name, uid, last, int64(opts.PageSize)+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Items) == int(opts.PageSize) {
			page.NextPageToken = encodePageToken("configuration-revision", scope, []string{strconv.FormatInt(last, 10)})
			break
		}
		if err = rows.Scan(&last); err != nil {
			return page, err
		}
		page.Items = append(page.Items, last)
	}
	return page, rows.Err()
}
