package wda

import "time"

func EndWithin() time.Duration     { return endWithin }
func SetEndWithin(d time.Duration) { endWithin = d }
