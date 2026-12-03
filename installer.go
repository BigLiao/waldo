package waldo

import _ "embed"

// ReleaseInstallScript is the same installer published with every release.
//
//go:embed install.sh
var ReleaseInstallScript string
