---
topic: schema-policy
title: Schema Policy
---

# Schema Policy

Fahis reads and writes several versioned documents: the configuration file, YAML tests, MCP tool inputs, run reports, and the worker protocol. Each one carries a schema number. This page says what that number promises and what a reader does when it meets a number it does not support.

## 1. What Is Stable

Schema 1 is the stable version of:

- the configuration file `fahis.config.json`, with `"schemaVersion": 1` (see [Configuration](configuration.md));
- YAML tests, with `schemaVersion: 1` (see [YAML Tests](yaml-tests.md));
- MCP tools and their inputs (see [MCP Server](mcp.md));
- the run report `run.json`, with `schemaVersion: 1` (see [Reports](reports.md));
- the worker protocol, protocol 1 (see [Remote Workers](workers.md)).

The machine-readable schemas for the configuration, tests, MCP, workers and reports live in the repository's `schemas/` folder.

## 2. Unknown Fields Are Refused

Schema 1 rejects unknown fields. A configuration file, YAML test, MCP input or worker message that contains a field schema 1 does not define fails with `INVALID_INPUT`. The field is not ignored. A misspelled key therefore fails at once instead of silently changing nothing.

## 3. Changes That Change Accepted Input

An addition that changes which inputs are accepted needs an explicit schema or version decision. The decision is recorded in the changelog before the change ships. Because schema 1 refuses unknown fields, adding a field is such a change: it makes an input accepted that was refused before.

## 4. Newer Major Schemas

A reader that meets a schema version newer than the one it supports refuses the document with `INVALID_INPUT`. It never reinterprets the document as if it were an older version. For example, a configuration file with `"schemaVersion": 2` is refused by a reader that supports only version 1, and the reader does not try to read the fields it does recognize.

## 5. Migration Tooling

Migration tooling, when it exists, writes the migrated document to a separate file so that a person can review it. It never overwrites a test or any other input file in place. The reviewer compares the two files and decides which one to keep.

## 6. How the Rule Is Tested

The test suite in `tests/docs/schema_policy_test.go` checks the refusals described above. It loads a configuration file with an unknown top-level field, and one with `schemaVersion` 2. It parses a YAML test with an unknown key, and one with `schemaVersion: 2`. Each case must fail with `INVALID_INPUT`.
