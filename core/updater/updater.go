// Package updater 定义产品固件检查和烧录的通用数据。
package updater

type ImageInfo struct {
	Format        string
	Version       string
	ProjectName   string
	Size          int
	FlashOffset   uint32
	HardwareID    uint32
	BoardID       uint32
	BoardRevision uint16
	Notes         string
}

const (
	StageReset        = "reset"
	StageSync         = "sync"
	StageErase        = "erase"
	StageTransferring = "transferring"
	StageVerifying    = "verifying"
	StageRebooting    = "rebooting"
)

type Progress struct {
	Stage      string
	SentBytes  int
	TotalBytes int
	Message    string
}

type FlashOptions struct {
	BaudRate   int
	Offset     uint32
	VerifyMD5  bool // 显式启用校验。
	SkipMD5    bool // 默认校验，仅在未显式启用时允许跳过。
	OnProgress func(Progress)
}
