package controller

import (
	"errors"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// resolveEffectiveTaskGroup resolves a task's single billing group before any
// upstream submission. Pinned channels may still carry the token's group list.
func resolveEffectiveTaskGroup(c *gin.Context, info *relaycommon.RelayInfo, channelID int) (string, error) {
	group := common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	if group == "" {
		group = info.UsingGroup
	}
	groups := model.ParseTokenGroups(group)
	if len(groups) == 1 && groups[0] != "auto" {
		group = groups[0]
	} else {
		if len(groups) == 0 {
			groups = model.ParseTokenGroups(info.TokenGroup)
		}
		if group == "auto" || info.TokenGroup == "auto" {
			groups = service.GetRequestAutoGroups(c, info.UserGroup)
		}
		group = ""
		for _, candidate := range groups {
			if candidate != "auto" && model.IsChannelEnabledForGroupModel(candidate, info.OriginModelName, channelID) {
				group = candidate
				break
			}
		}
	}
	if group == "" || !utf8.ValidString(group) || utf8.RuneCountInString(group) > model.TaskGroupMaxLength {
		return "", errors.New("cannot resolve a valid billing group for the selected task channel")
	}
	return group, nil
}
