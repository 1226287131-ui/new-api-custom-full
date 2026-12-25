package controller

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This regression belongs to the production release's task submission lifecycle.
func TestExecuteTaskSubmissionResolvesBillingGroupBeforeUpstream(t *testing.T) {
	tests := []struct {
		name      string
		groups    string
		wantGroup string
		wantError bool
	}{
		{name: "long token list persists effective group", groups: "default," + strings.Repeat("unavailable,", 12) + "video", wantGroup: "video"},
		{name: "unavailable group list rejects before submit", groups: "default,unavailable", wantError: true},
		{name: "legacy column length rejects before submit", groups: strings.Repeat("组", model.TaskGroupMaxLength+1), wantError: true},
		{name: "Chinese group fits legacy column", groups: strings.Repeat("组", model.TaskGroupMaxLength), wantGroup: strings.Repeat("组", model.TaskGroupMaxLength)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			events := make([]string, 0, 3)
			database := setupTaskSubmissionDatabase(t, true, &events)
			require.NoError(t, database.AutoMigrate(&model.Ability{}))
			t.Cleanup(func() { require.NoError(t, database.Migrator().DropTable(&model.Ability{})) })
			require.NoError(t, database.Create(&model.Channel{Id: 1, Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled, Group: "video", Models: "plugin-model"}).Error)
			require.NoError(t, database.Create(&model.Ability{Group: "video", Model: "plugin-model", ChannelId: 1, Enabled: true}).Error)
			previousCache := common.MemoryCacheEnabled
			common.MemoryCacheEnabled = true
			model.InitChannelCache()
			t.Cleanup(func() { common.MemoryCacheEnabled = previousCache })
			billing := &taskSubmissionTestBilling{events: &events}
			c := taskSubmissionTestContext()
			info := taskSubmissionRelayInfo(billing)
			info.TokenGroup, info.UsingGroup = test.groups, test.groups
			submissions := 0
			outcome, taskErr := executeTaskSubmissionWith(c, info, func(_ *gin.Context, current *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *dto.TaskError) {
				submissions++
				assert.Equal(t, test.wantGroup, current.UsingGroup)
				assert.Equal(t, test.wantGroup, common.GetContextKeyString(c, constant.ContextKeyUsingGroup))
				return &relay.TaskSubmitResult{UpstreamTaskID: "upstream_private", Platform: constant.TaskPlatform("plugin"), Quota: 123}, nil
			})
			if test.wantError {
				require.NotNil(t, taskErr)
				assert.Equal(t, "invalid_task_billing_group", taskErr.Code)
				assert.Nil(t, outcome)
				assert.Zero(t, submissions)
				assert.Equal(t, []string{"refund"}, events)
				var count int64
				require.NoError(t, database.Model(&model.Task{}).Count(&count).Error)
				assert.Zero(t, count)
				return
			}
			require.Nil(t, taskErr)
			require.NotNil(t, outcome)
			assert.Equal(t, 1, submissions)
			assert.Equal(t, []string{"reserve", "insert", "settle"}, events)
			assert.Zero(t, billing.refunds)
			var persisted model.Task
			require.NoError(t, database.Where("task_id = ?", "task_public").First(&persisted).Error)
			assert.Equal(t, test.wantGroup, persisted.Group)
			assert.Equal(t, 123, persisted.Quota)
			assert.Equal(t, "upstream_private", persisted.PrivateData.UpstreamTaskID)
			assert.False(t, c.Writer.Written())
		})
	}
}
