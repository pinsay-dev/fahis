// Package benchsite builds the benchmark site (the v2 pages and the v1 backup under docs/v1/ and docs/ar/v1/) from the benchmark's data
// files under docs/benchmark. Every number on the page is a cell of a report table or a value derived from the
// raw runs, shown exactly as written there.
package benchsite

//go:generate go run ./gen
