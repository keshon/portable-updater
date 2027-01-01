package portableupdater

import "embed"

// Files contains the canonical distribution assets used by first-time setup.
//
//go:embed examples/*.json LICENSE THIRD-PARTY-LICENSES.txt
var Files embed.FS
