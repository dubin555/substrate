-- Copyright 2026 The Agent Substrate Authors
--
-- Licensed under the Apache License, Version 2.0 (the "License");
-- you may not use this file except in compliance with the License.
-- You may obtain a copy of the License at
--
--     http://www.apache.org/licenses/LICENSE-2.0
--
-- Unless required by applicable law or agreed to in writing, software
-- distributed under the License is distributed on an "AS IS" BASIS,
-- WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
-- See the License for the specific language governing permissions and
-- limitations under the License.

-- +goose Up

-- A new atespace with the same name must not inherit old revisions.
CREATE TABLE configuration_revisions (
    atespace text NOT NULL,
    atespace_uid text NOT NULL,
    name text NOT NULL,
    uid text NOT NULL,
    version bigint NOT NULL,
    proto bytea NOT NULL,
    PRIMARY KEY (atespace, name, uid, version)
);

CREATE TABLE configuration_heads (
    atespace text NOT NULL REFERENCES atespaces(name) ON DELETE RESTRICT,
    name text NOT NULL,
    uid text NOT NULL,
    version bigint NOT NULL,
    PRIMARY KEY (atespace, name),
    FOREIGN KEY (atespace, name, uid, version)
        REFERENCES configuration_revisions(atespace, name, uid, version)
);
