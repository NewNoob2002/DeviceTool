package baud

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Key 以转接器 USB 序列号与目标产品序列号区分记录。允许缺少一项。
type Key struct {
	USBSerial    string `json:"usb_serial,omitempty"`
	DeviceSerial string `json:"device_serial,omitempty"`
}

type Store interface {
	Last(Key) (int, error)
	Remember(Key, int) error
}

type record struct {
	Key
	Baud int `json:"baud"`
}

// FileStore 将记录保存在本地 JSON 文件。一个进程应为同一路径共享一个实例。
type FileStore struct {
	Path string
	mu   sync.Mutex
}

// Last 优先精确匹配；设备序列号未知时，按 USB 转接器取最新记录。
func (s *FileStore) Last(key Key) (int, error) {
	if key == (Key{}) {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.read()
	if err != nil {
		return 0, err
	}
	for i := len(records) - 1; i >= 0; i-- {
		r := records[i]
		if key.DeviceSerial == "" && key.USBSerial == r.USBSerial ||
			key.USBSerial == "" && key.DeviceSerial == r.DeviceSerial ||
			key == r.Key {
			return r.Baud, nil
		}
	}
	return 0, nil
}

// Remember 在同一目录生成完整文件，关闭后用 rename 替换旧记录。
func (s *FileStore) Remember(key Key, rate int) error {
	if key == (Key{}) {
		return nil
	}
	if rate < 9600 || rate > 230400 {
		return fmt.Errorf("baud: invalid saved rate %d", rate)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := s.read()
	if err != nil {
		return err
	}
	entry := record{Key: key, Baud: rate}
	if len(records) > 0 && records[len(records)-1] == entry {
		return nil
	}
	records = slices.DeleteFunc(records, func(r record) bool { return r.Key == key })
	records = append(records, entry)

	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "rs232-baud-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(records)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.Path)
}

func (s *FileStore) read() ([]record, error) {
	b, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []record
	if err := json.Unmarshal(b, &records); err != nil {
		return nil, fmt.Errorf("baud: read saved rates: %w", err)
	}
	for _, r := range records {
		if r.Key == (Key{}) || r.Baud < 9600 || r.Baud > 230400 {
			return nil, errors.New("baud: invalid saved rate record")
		}
	}
	return records, nil
}
