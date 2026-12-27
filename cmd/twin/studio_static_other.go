//go:build !windows

package main

import "os"

func studioStaticReparse(info os.FileInfo) bool { return false }
