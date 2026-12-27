package main

// Windows directory FlushFileBuffers is unsupported; file FlushFileBuffers
// happens before both backup and manifest are accepted.
func studioArchiveSyncDir(_ string) error { return nil }
