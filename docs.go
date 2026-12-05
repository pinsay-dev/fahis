package fahis

import "embed"

// Docs holds the user docs and the agent skills, so `fahis docs`, the MCP get_docs tool and `fahis init`
// work from the npm package alone.
//
//go:embed docs/en/*.md docs/ar/*.md skills/en/*.md skills/ar/*.md
var Docs embed.FS
