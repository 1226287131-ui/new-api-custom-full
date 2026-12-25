package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestResolveEffectiveTaskGroup(t *testing.T) {
	previousDB, previousCache := model.DB, common.MemoryCacheEnabled
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	t.Cleanup(func() {
		model.DB, common.MemoryCacheEnabled = previousDB, previousCache
		common.SetDatabaseTypes(previousMain, previousLog)
	})
	initModelListColumnNames(t)
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, database.AutoMigrate(&model.Ability{}))
	require.NoError(t, database.Create(&[]model.Ability{
		{Group: "video", Model: "video-model", ChannelId: 108, Enabled: true},
		{Group: "default", Model: "other-model", ChannelId: 108, Enabled: true},
		{Group: "disabled", Model: "video-model", ChannelId: 108, Enabled: false},
	}).Error)
	model.DB, common.MemoryCacheEnabled = database, false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)

	tests := []struct {
		name       string
		tokenGroup string
		usingGroup string
		autoGroup  string
		want       string
		wantError  bool
	}{
		{name: "checks model ability in token order", tokenGroup: "default,disabled,video", usingGroup: "default,disabled,video", want: "video"},
		{name: "keeps resolved group", tokenGroup: "video,default", usingGroup: "default", want: "default"},
		{name: "keeps automatic selection", tokenGroup: "auto", usingGroup: "auto", autoGroup: "video", want: "video"},
		{name: "resolves token when using group missing", tokenGroup: "default,video", want: "video"},
		{name: "rejects unavailable candidates", tokenGroup: "default,disabled", usingGroup: "default,disabled", wantError: true},
		{name: "rejects missing group", wantError: true},
		{name: "rejects oversized resolved group", usingGroup: strings.Repeat("组", model.TaskGroupMaxLength+1), wantError: true},
		{name: "counts characters instead of bytes", usingGroup: strings.Repeat("组", model.TaskGroupMaxLength), want: strings.Repeat("组", model.TaskGroupMaxLength)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			if test.autoGroup != "" {
				common.SetContextKey(c, constant.ContextKeyAutoGroup, test.autoGroup)
			}
			info := &relaycommon.RelayInfo{TokenGroup: test.tokenGroup, UsingGroup: test.usingGroup, OriginModelName: "video-model"}
			group, err := resolveEffectiveTaskGroup(c, info, 108)
			if test.wantError {
				require.Error(t, err)
				assert.Empty(t, group)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, group)
		})
	}
}
