package controllers

import (
	"cloudhouse/backend/common/notify"
	"cloudhouse/backend/common/wameta"
)

func waPeriod(p notify.Period) wameta.Period { return wameta.Period{Year: p.Year, Month: p.Month} }
