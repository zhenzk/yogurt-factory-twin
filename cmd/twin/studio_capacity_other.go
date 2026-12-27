//go:build !windows && !linux

package main

func studioDiskBytes(_ string) (free, total uint64, known bool) { return 0, 0, false }
