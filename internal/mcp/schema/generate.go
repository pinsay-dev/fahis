package schema

//go:generate go run ./cmd/schemagen -out ../../../schemas

//go:generate go run ./tsgen/cmd/tsgen -out ../../../sdk/typescript/src/generated.ts -test-schema ../../../schemas/test.v1.schema.json
