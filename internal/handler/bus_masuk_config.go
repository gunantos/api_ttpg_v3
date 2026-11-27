package handler

import (
	"net/http"

	"github.com/andtho89/ttpg/internal/db"
	"github.com/andtho89/ttpg/internal/models"
	"github.com/andtho89/ttpg/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func BusConfigList(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var rows []models.BusConfig
	if err := db.BusDB.Order("id_configs asc").Find(&rows).Error; err != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal mengambil config bus", nil)
		return
	}
	response.Success(c, http.StatusOK, "Config bus ditemukan", rows, nil)
}

func BusConfigSave(c *gin.Context) {
	if db.BusDB == nil {
		response.Error(c, http.StatusServiceUnavailable, "Database bus masuk belum tersedia", nil)
		return
	}
	var req struct {
		KeyConfigs   string `json:"key_configs" binding:"required"`
		ValueConfigs string `json:"value_configs"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Data tidak valid", nil)
		return
	}
	row := models.BusConfig{KeyConfigs: req.KeyConfigs, ValueConfigs: req.ValueConfigs}
	res := db.BusDB.Model(&models.BusConfig{}).Where("key_configs = ?", req.KeyConfigs).Updates(map[string]any{"value_configs": req.ValueConfigs})
	if res.Error != nil {
		response.Error(c, http.StatusInternalServerError, "Gagal menyimpan config", nil)
		return
	}
	if res.RowsAffected == 0 {
		if err := db.BusDB.Create(&row).Error; err != nil {
			response.Error(c, http.StatusInternalServerError, "Gagal membuat config", nil)
			return
		}
	}
	var saved models.BusConfig
	_ = db.BusDB.Where("key_configs = ?", req.KeyConfigs).First(&saved).Error
	response.Success(c, http.StatusOK, "Config bus tersimpan", saved, nil)
}
