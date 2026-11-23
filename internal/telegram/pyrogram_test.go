package telegram

import (
	"encoding/base64"
	"encoding/binary"
	"testing"
)

func TestPyrogramSessionDoesNotRequireMatchingConfiguredAPIID(t *testing.T) {
	sessionBytes := make([]byte, 271)
	sessionBytes[0] = 2
	binary.BigEndian.PutUint32(sessionBytes[1:5], 24168862)
	binary.BigEndian.PutUint64(sessionBytes[262:270], 12345)

	encoded := base64.StdEncoding.EncodeToString(sessionBytes)
	data, err := pyrogramSession(encoded)
	if err != nil {
		t.Fatalf("pyrogramSession rejected a valid session: %v", err)
	}
	if data.UserID != 12345 {
		t.Fatalf("session user id = %d, want 12345", data.UserID)
	}
}
