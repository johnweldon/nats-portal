package content

import "embed"

//go:embed pages/* static/* templates/* sources.yaml
var FS embed.FS
