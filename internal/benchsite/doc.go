// Package benchsite builds the benchmark site (docs/index.html, docs/ar/index.html) from the benchmark's data
// files under docs/benchmark. Every number on the page is a cell of a report table or a value derived from the
// raw runs, shown exactly as written there.
package benchsite

//go:generate go run ./gen
