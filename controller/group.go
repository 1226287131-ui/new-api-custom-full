package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func GetGroups(c *gin.Context) {
	groupNames := make([]string, 0)
	for groupName := range ratio_setting.GetGroupRatioCopy() {
		groupNames = append(groupNames, groupName)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    groupNames,
	})
}

func GetUserGroups(c *gin.Context) {
	usableGroups := make(map[string]map[string]any)
	userGroup := ""
	userId := c.GetInt("id")
	userGroup, _ = model.GetUserGroup(userId, false)
	userUsableGroups := service.GetUserUsableGroups(userGroup)
	for groupName, _ := range ratio_setting.GetGroupRatioCopy() {
		// UserUsableGroups contains the groups that the user can use
		if desc, ok := userUsableGroups[groupName]; ok {
			ratioInfo, err := service.ResolveUserGroupRatio(c, userId, userGroup, groupName)
			if err != nil {
				common.ApiError(c, err)
				return
			}
			usableGroups[groupName] = map[string]any{
				"ratio": ratioInfo.GroupRatio,
				"desc":  desc,
			}
		}
	}
	if _, ok := userUsableGroups["auto"]; ok {
		usableGroups["auto"] = map[string]any{
			"ratio": "auto",
			"desc":  setting.GetUsableGroupDescription("auto"),
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    usableGroups,
	})
}

func userGroupMarkupTarget(c *gin.Context) (*model.User, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "invalid user_id")
		return nil, false
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiErrorMsg(c, "user does not exist")
		return nil, false
	}
	if c.GetInt("role") < common.RoleAdminUser || !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorT(c, "No permission to update users of same or higher permission level")
		return nil, false
	}
	return user, true
}

func GetUserGroupMarkup(c *gin.Context) {
	user, ok := userGroupMarkupTarget(c)
	if !ok {
		return
	}
	bps, err := model.GetUserGroupMarkup(user.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"percent": float64(bps) / 100})
}

func UpdateUserGroupMarkup(c *gin.Context) {
	user, ok := userGroupMarkupTarget(c)
	if !ok {
		return
	}
	var req struct {
		Percent *float64 `json:"percent"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Percent == nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	previous, err := model.SetUserGroupMarkup(user.Id, *req.Percent)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, user.Id, "user.group_markup", map[string]any{
		"username":         user.Username,
		"previous_percent": float64(previous) / 100,
		"percent":          *req.Percent,
	})
	common.ApiSuccess(c, gin.H{"percent": *req.Percent})
}

type groupUserRatioRequest struct {
	UserID int     `json:"user_id"`
	Ratio  float64 `json:"ratio"`
}

func validateGroupUserRatioGroup(c *gin.Context) (string, bool) {
	group := strings.TrimSpace(c.Param("group"))
	if group == "" || !ratio_setting.ContainsGroupRatio(group) {
		common.ApiErrorMsg(c, "billing group does not exist")
		return "", false
	}
	return group, true
}

// GetGroupUserRatios lists user-specific ratios for a billing group.
func GetGroupUserRatios(c *gin.Context) {
	group, ok := validateGroupUserRatioGroup(c)
	if !ok {
		return
	}
	entries, err := model.ListGroupUserRatios(group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, entries)
}

// UpsertGroupUserRatio creates or updates one user's ratio in a billing group.
func UpsertGroupUserRatio(c *gin.Context) {
	group, ok := validateGroupUserRatioGroup(c)
	if !ok {
		return
	}
	var req groupUserRatioRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if req.UserID <= 0 {
		common.ApiErrorMsg(c, "user_id must be positive")
		return
	}
	if err := model.ValidateGroupUserRatio(req.Ratio); err != nil {
		common.ApiError(c, err)
		return
	}
	if _, err := model.GetUserById(req.UserID, false); err != nil {
		common.ApiErrorMsg(c, "user does not exist")
		return
	}
	entry, err := model.UpsertGroupUserRatio(req.UserID, group, req.Ratio)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, entry)
}

// DeleteGroupUserRatio removes one user's override from a billing group.
func DeleteGroupUserRatio(c *gin.Context) {
	group, ok := validateGroupUserRatioGroup(c)
	if !ok {
		return
	}
	userID, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || userID <= 0 {
		common.ApiErrorMsg(c, "invalid user_id")
		return
	}
	if err := model.DeleteGroupUserRatio(group, userID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiErrorMsg(c, "user-specific ratio does not exist")
			return
		}
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
