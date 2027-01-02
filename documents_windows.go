package main

import "golang.org/x/sys/windows"

func init() {
	// Windows can redirect Documents to OneDrive or another drive.
	documentsDir, _ = windows.KnownFolderPath(windows.FOLDERID_Documents, windows.KF_FLAG_DONT_VERIFY)
}
