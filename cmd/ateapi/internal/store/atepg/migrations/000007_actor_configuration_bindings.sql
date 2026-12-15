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

-- The binding proto includes its UID and version.
CREATE TABLE actor_configuration_bindings (
    atespace text NOT NULL,
    actor_name text NOT NULL,
    proto bytea NOT NULL,
    PRIMARY KEY (atespace, actor_name),
    FOREIGN KEY (atespace, actor_name) REFERENCES actors(atespace, name) ON DELETE CASCADE
);

-- Prevent removing a configuration while a current binding uses it.
CREATE TABLE configuration_references (
    atespace text NOT NULL,
    actor_name text NOT NULL,
    source_name text NOT NULL,
    PRIMARY KEY (atespace, actor_name, source_name),
    FOREIGN KEY (atespace, actor_name) REFERENCES actor_configuration_bindings(atespace, actor_name) ON DELETE CASCADE,
    FOREIGN KEY (atespace, source_name) REFERENCES configuration_heads(atespace, name) ON DELETE RESTRICT
);

CREATE INDEX configuration_source_actors ON configuration_references (atespace, source_name);
