package posting

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

func (p Posting) ContentHash() ([32]byte, error) {
	p.ExternalID = ""
	p.Raw = nil
	p.UpdatedAt = time.Time{}
	data, err := json.Marshal(p)
	if err != nil {
		return [32]byte{}, fmt.Errorf("marshal posting content :%w", err)
	}
	return sha256.Sum256(data), nil
}
