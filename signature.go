package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"time"
)

// validSignature reports whether signature is the hex HMAC-SHA256 of
//
//	expires + "\n" + file_url + "\n" + print_command
//
// keyed with this machine's hostname followed by today's local date
// (yyyy-mm-dd), and expires (Unix seconds) has not passed. It is required to run
// a caller-supplied print command.
//
// Both parts of the key are public (/pc-info reports the hostname), so this
// only catches malformed or stale requests; it does not authenticate the caller.
func validSignature(params map[string]interface{}, signature string) bool {
	now := time.Now()
	hostname, err := os.Hostname()
	expires, ok := paramInt(params["expires"])
	fileURL, _ := params["file_url"].(string)
	command, _ := params["print_command"].(string)

	// A newline in the URL would let part of the signed command be moved into it.
	if err != nil || !ok || int64(expires) < now.Unix() || strings.Contains(fileURL, "\n") {
		return false
	}

	mac := hmac.New(sha256.New, []byte(hostname+now.Format("2006-01-02")))
	mac.Write([]byte(strconv.Itoa(expires) + "\n" + fileURL + "\n" + command))
	want := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(want), []byte(strings.ToLower(signature)))
}
