package content

import "embed"

//go:embed pages/* static/* templates/*
var FS embed.FS
