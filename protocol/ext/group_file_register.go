package ext

// The group-file directory has twenty callable services. ntv2-download.ts is
// their shared serializer/deserializer helper and has no independent command.
func init() {
	registrations := []struct {
		name    string
		service Registrable
	}{
		{"upload-group-file-request", UploadGroupFileRequest},
		{"upload-private-file-request", UploadPrivateFileRequest},
		{"trans-group-file", TransGroupFile},
		{"rename-group-folder", RenameGroupFolder},
		{"rename-group-file", RenameGroupFile},
		{"publish-group-file", PublishGroupFile},
		{"move-group-file", MoveGroupFile},
		{"list-group-files-page", ListGroupFilesPage},
		{"get-private-video-url", GetPrivateVideoUrl},
		{"get-private-ptt-url", GetPrivatePttUrl},
		{"get-private-file-url", GetPrivateFileUrl},
		{"get-group-video-url", GetGroupVideoUrl},
		{"get-group-ptt-url", GetGroupPttUrl},
		{"get-group-file-url", GetGroupFileUrl},
		{"get-group-file-space", GetGroupFileSpace},
		{"get-group-file-count", GetGroupFileCount},
		{"finalize-offline-file", FinalizeOfflineFile},
		{"delete-group-folder", DeleteGroupFolder},
		{"delete-group-file", DeleteGroupFile},
		{"create-group-folder", CreateGroupFolder},
	}
	for _, registration := range registrations {
		DefaultRegistry.MustRegister("group-file", registration.name, registration.service)
	}
}
