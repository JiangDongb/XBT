package handler

import (
	"github.com/gin-gonic/gin"
	"xbt2/server/internal/common"
	"xbt2/server/internal/service"
)

type AutoSignHandler struct {
	svc *service.AutoSigner
}

func NewAutoSignHandler(svc *service.AutoSigner) *AutoSignHandler {
	return &AutoSignHandler{svc: svc}
}

// Status 返回自动签到的配置与最近一次执行结果
func (h *AutoSignHandler) Status(c *gin.Context) {
	common.Success(c, h.svc.Status())
}

// Run 立即扫描一次(管理员), 不受时间窗限制, 便于验证
func (h *AutoSignHandler) Run(c *gin.Context) {
	common.Success(c, h.svc.RunNow())
}

type setDaysRequest struct {
	Days []int `json:"days" binding:"required"`
}

// SetDays 运行时调整自动签到的星期(1=周一 ... 7=周日), 落库后重启仍生效
func (h *AutoSignHandler) SetDays(c *gin.Context) {
	var req setDaysRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.Fail(c, 400, "invalid request")
		return
	}
	days, err := h.svc.SetDays(req.Days)
	if err != nil {
		common.Fail(c, 400, err.Error())
		return
	}
	common.Success(c, gin.H{"days": days})
}
