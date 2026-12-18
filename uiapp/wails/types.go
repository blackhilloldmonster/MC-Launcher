package wails

// Instance is the UI-facing instance DTO.
type Instance struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PlayerName  string `json:"playerName"`
	VersionID   string `json:"versionId"`
	JavaPath    string `json:"javaPath"`
	MaxMemoryMB int    `json:"maxMemoryMB"`
	Status      string `json:"status"`
	World       string `json:"world"`
	Icon        string `json:"icon"`
	AutoBackup  bool   `json:"autoBackup"`
	BackupKeep  int    `json:"backupKeep"`
}

// InstanceInput is the create/update payload.
type InstanceInput struct {
	Name        string `json:"name"`
	PlayerName  string `json:"playerName"`
	VersionID   string `json:"versionId"`
	JavaPath    string `json:"javaPath"`
	MaxMemoryMB int    `json:"maxMemoryMB"`
	AutoBackup  bool   `json:"autoBackup"`
	BackupKeep  int    `json:"backupKeep"`
}

// Settings is the UI-facing settings DTO.
type Settings struct {
	PlayerName     string `json:"playerName"`
	PlayerUUID     string `json:"playerUuid"`
	FirstRun       bool   `json:"firstRun"`
	Concurrency    int    `json:"concurrency"`
	LogKeep        int    `json:"logKeep"`
	Theme          string `json:"theme"`
	TrayIconStyle  string `json:"trayIconStyle"`
	DownloadSource string `json:"downloadSource"`
}

// RuntimeState is the UI-facing runtime status DTO.
type RuntimeState struct {
	Component string `json:"component"`
	Major     int    `json:"major"`
	Platform  string `json:"platform"`
	Status    string `json:"status"`
	Path      string `json:"path"`
	Source    string `json:"source"`
}

// ProcessState is the UI-facing game process state.
type ProcessState struct {
	Running     bool   `json:"running"`
	PID         int    `json:"pid"`
	LogPath     string `json:"logPath"`
	ExitCode    int    `json:"exitCode"`
	Finished    bool   `json:"finished"`
	Message     string `json:"message"`
	CrashReport string `json:"crashReport"`
}

// WorldInfo is the UI-facing world DTO.
type WorldInfo struct {
	DirName    string `json:"dirName"`
	Name       string `json:"name"`
	Mode       string `json:"mode"`
	Version    string `json:"version"`
	LastPlayed string `json:"lastPlayed"`
	SizeBytes  int64  `json:"sizeBytes"`
	IconPath   string `json:"iconPath"`
	Error      string `json:"error"`
}

// BackupInfo is the UI-facing backup DTO.
type BackupInfo struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"`
	Note      string `json:"note"`
	CreatedAt string `json:"createdAt"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
}

// RuntimeSource is a selectable direct JRE download.
type RuntimeSource struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Version    string   `json:"version"`
	Major      int      `json:"major"`
	Component  string   `json:"component"`
	Platform   string   `json:"platform"`
	URL        string   `json:"url"`
	MirrorURLs []string `json:"mirrorUrls,omitempty"`
	Size       int64    `json:"size"`
	SHA256     string   `json:"sha256"`
	Note       string   `json:"note"`
}
