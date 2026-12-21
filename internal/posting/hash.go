package posting

import (
	"crypto/sha256"
	"encoding/json"
	"time"
)

func (p Posting) ContentHash() [32]byte {
	p.ExternalID = ""
	p.Raw = nil
	p.UpdatedAt = time.Time{}
	data, err := json.Marshal(p)
	if err != nil {
		return [32]byte{}
	}
	return sha256.Sum256(data)
}
