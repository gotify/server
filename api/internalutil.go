package api

import (
	"errors"
	"math/bits"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

// bind is ctx.Bind limited to JSON and form values.
func bind(ctx *gin.Context, obj any) error {
	switch ctx.ContentType() {
	case binding.MIMEJSON:
		return ctx.MustBindWith(obj, binding.JSON)
	case binding.MIMEMultipartPOSTForm:
		return ctx.MustBindWith(obj, binding.FormMultipart)
	default:
		return ctx.MustBindWith(obj, binding.Form)
	}
}

func withID(ctx *gin.Context, name string, f func(id uint)) {
	if id, err := strconv.ParseUint(ctx.Param(name), 10, bits.UintSize); err == nil {
		f(uint(id))
	} else {
		ctx.AbortWithError(400, errors.New("invalid id"))
	}
}
