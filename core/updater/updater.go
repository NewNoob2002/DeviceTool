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
	// ErasedData 列出镜像写入范围覆盖的用户数据分区。
	ErasedData []string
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

// WriteRegion 描述在同一 ROM 会话内额外写入的扇区对齐区域。
type WriteRegion struct {
	Offset uint32
	Data   []byte
}

type FlashOptions struct {
	BaudRate    int
	Offset      uint32
	FlashSize   uint32        // 0 时使用烧录器默认值（4 MB）
	ExtraWrites []WriteRegion // 在主镜像之前按序写入，复位前与主镜像一起校验
	VerifyMD5   bool          // 显式启用校验。
	SkipMD5     bool          // 默认校验，仅在未显式启用时允许跳过。
	OnProgress  func(Progress)
}
