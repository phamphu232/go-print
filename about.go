package main

import (
	"strconv"
	"time"
)

// buildVersion được gán lúc build (-ldflags "-X main.buildVersion=<unix time>"), xem build.sh.
var buildVersion = "0"

// versionString trả về version dạng ymdHi (2 số năm) theo giờ Việt Nam (UTC+7), vd 2611082155.
func versionString() string {
	v, _ := strconv.ParseInt(buildVersion, 10, 64)
	if v <= 0 {
		return "Dev"
	}
	return time.Unix(v, 0).In(time.FixedZone("ICT", 7*3600)).Format("060102.1504")
}
