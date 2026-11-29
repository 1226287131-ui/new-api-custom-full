package controller

import (
	"bytes"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserGroupMarkupDatabaseMatrix(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, dialect := range []struct{ name, env string }{
		{"sqlite", ""}, {"mysql", "TEST_MARKUP_MYSQL_DSN"}, {"postgres", "TEST_MARKUP_POSTGRES_DSN"},
	} {
		for _, upgrade := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade=%v", dialect.name, upgrade), func(t *testing.T) {
				dsn := os.Getenv(dialect.env)
				if dialect.env != "" && dsn == "" {
					t.Skip(dialect.env + " is not configured")
				}
				db := modelManagementDB(t, dialect.name, dsn)
				oldBatch, oldConsume := common.BatchUpdateEnabled, common.LogConsumeEnabled
				common.BatchUpdateEnabled, common.LogConsumeEnabled = false, true
				t.Cleanup(func() { common.BatchUpdateEnabled, common.LogConsumeEnabled = oldBatch, oldConsume })
				// The released source has users and group overrides, without the
				// new markup table. Upgrade must preserve its funds and rules.
				require.NoError(t, db.AutoMigrate(&model.GroupUserRatio{}, &model.Token{}, &model.Channel{}, &model.Log{}))
				user := model.User{Id: 780501, Username: "markup-customer", AffCode: "markup-customer", Password: "fixture", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 1_000_000, UsedQuota: 1234, Group: "customer"}
				if upgrade {
					require.NoError(t, db.Create(&user).Error)
					require.NoError(t, db.Create(&model.GroupUserRatio{UserID: user.Id, Group: "override", Ratio: 0.4}).Error)
					require.NoError(t, db.Create(&model.Log{UserId: user.Id, Type: model.LogTypeTopup, Quota: 500000, Content: "historical top-up"}).Error)
				}
				common.IsMasterNode = true
				for range 2 {
					require.NoError(t, model.InitDB())
					connection, err := model.DB.DB()
					require.NoError(t, err)
					t.Cleanup(func() { assert.NoError(t, connection.Close()) })
				}
				model.LOG_DB = db
				if !upgrade {
					require.NoError(t, db.Create(&user).Error)
					require.NoError(t, db.Create(&model.GroupUserRatio{UserID: user.Id, Group: "override", Ratio: 0.4}).Error)
				}
				var before model.User
				require.NoError(t, db.First(&before, user.Id).Error)
				assert.Equal(t, user.Quota, before.Quota)
				assert.Equal(t, user.UsedQuota, before.UsedQuota)
				markup, err := model.GetUserGroupMarkup(user.Id)
				require.NoError(t, err)
				assert.Zero(t, markup)
				for _, invalid := range []float64{-1, 1000.01, 0.001, math.NaN(), math.Inf(1)} {
					_, err := model.SetUserGroupMarkup(user.Id, invalid)
					require.Error(t, err)
				}
				_, err = model.SetUserGroupMarkup(987654, 20)
				require.Error(t, err)
				for _, percent := range []float64{20, 20, 12.34, 1000, 0, 20} {
					_, err := model.SetUserGroupMarkup(user.Id, percent)
					require.NoError(t, err)
					bps, err := model.GetUserGroupMarkup(user.Id)
					require.NoError(t, err)
					assert.InDelta(t, percent, float64(bps)/100, 0.00001)
				}
				var count int64
				require.NoError(t, db.Model(&model.UserGroupMarkup{}).Where("user_id = ?", user.Id).Count(&count).Error)
				assert.EqualValues(t, 1, count)
				require.NoError(t, db.First(&before, user.Id).Error)
				assert.Equal(t, user.Quota, before.Quota)
				assert.Equal(t, user.UsedQuota, before.UsedQuota)

				savedRatios := ratio_setting.GroupRatio2JSONString()
				savedSpecial := ratio_setting.GroupGroupRatio2JSONString()
				t.Cleanup(func() {
					require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(savedRatios))
					require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(savedSpecial))
				})
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"base":0.8,"special":2,"override":3,"free":0}`))
				require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"customer":{"special":0.5}}`))
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				for _, tc := range []struct {
					group string
					want  float64
				}{
					{"base", 0.96}, {"special", 0.6}, {"override", 0.48}, {"free", 0},
				} {
					ratio, err := service.ResolveUserGroupRatio(ctx, user.Id, "customer", tc.group)
					require.NoError(t, err)
					assert.Equal(t, tc.want, ratio.GroupRatio, tc.group)
				}
				// A group added after saving the markup inherits it immediately.
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"base":0.8,"special":2,"override":3,"free":0,"new":0.25}`))
				ratio, err := service.ResolveUserGroupRatio(ctx, user.Id, "customer", "new")
				require.NoError(t, err)
				assert.Equal(t, 0.3, ratio.GroupRatio)
				_, err = model.SetUserGroupMarkup(user.Id, 50)
				require.NoError(t, err)
				ratio, err = service.ResolveUserGroupRatio(ctx, user.Id, "customer", "base")
				require.NoError(t, err)
				assert.Equal(t, 0.96, ratio.GroupRatio, "in-flight request keeps its percentage")
				fresh, _ := gin.CreateTestContext(httptest.NewRecorder())
				ratio, err = service.ResolveUserGroupRatio(fresh, user.Id, "customer", "base")
				require.NoError(t, err)
				assert.Equal(t, 1.2, ratio.GroupRatio, "next request sees the saved percentage")
				_, err = model.SetUserGroupMarkup(user.Id, 20)
				require.NoError(t, err)

				token := model.Token{UserId: user.Id, Key: "markup-test-key", Name: "markup-test", Status: common.TokenStatusEnabled, RemainQuota: 1_000_000}
				require.NoError(t, db.Create(&token).Error)
				channel := model.Channel{Name: "markup-fixture", Key: "unused", Status: common.ChannelStatusEnabled}
				require.NoError(t, db.Create(&channel).Error)
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"markup-test":1}`))
				require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"markup-test-call":0.01}`))
				info := &relaycommon.RelayInfo{UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: channel.Id}, UsingGroup: "base", UserGroup: "customer", OriginModelName: "markup-test", ForcePreConsume: true, UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}, StartTime: time.Now()}
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				perCall, err := helper.ModelPriceHelperPerCall(ctx, &relaycommon.RelayInfo{UserId: user.Id, UsingGroup: "base", UserGroup: "customer", OriginModelName: "markup-test-call"})
				require.NoError(t, err)
				assert.Equal(t, 4800, perCall.Quota)
				info.PriceData, err = helper.ModelPriceHelper(ctx, info, 10000, nil)
				require.NoError(t, err)
				assert.Equal(t, 0.96, info.PriceData.GroupRatioInfo.GroupRatio)
				assert.Equal(t, 9600, info.PriceData.QuotaToPreConsume)
				require.Nil(t, service.PreConsumeBilling(ctx, info.PriceData.QuotaToPreConsume, info))
				wallet, err := model.GetUserQuota(user.Id, true)
				require.NoError(t, err)
				assert.Equal(t, user.Quota-9600, wallet)
				_, err = model.SetUserGroupMarkup(user.Id, 50)
				require.NoError(t, err)
				service.PostTextConsumeQuota(ctx, info, &dto.Usage{PromptTokens: 5000, TotalTokens: 5000}, nil)
				wallet, err = model.GetUserQuota(user.Id, true)
				require.NoError(t, err)
				assert.Equal(t, user.Quota-4800, wallet)
				info.Billing.Refund(ctx)
				wallet, err = model.GetUserQuota(user.Id, true)
				require.NoError(t, err)
				assert.Equal(t, user.Quota-4800, wallet, "settled requests cannot refund again")
				var billedToken model.Token
				require.NoError(t, db.First(&billedToken, token.Id).Error)
				assert.Equal(t, 1_000_000-4800, billedToken.RemainQuota)
				var consumeLog model.Log
				require.NoError(t, model.LOG_DB.Where("type = ? AND user_id = ?", model.LogTypeConsume, user.Id).First(&consumeLog).Error)
				assert.Equal(t, 4800, consumeLog.Quota)
				var other struct {
					GroupRatio float64 `json:"group_ratio"`
					AdminInfo  struct {
						Markup float64 `json:"user_group_markup_percent"`
					} `json:"admin_info"`
				}
				require.NoError(t, common.UnmarshalJsonStr(consumeLog.Other, &other))
				assert.Equal(t, 0.96, other.GroupRatio)
				assert.Equal(t, 20.0, other.AdminInfo.Markup)
				_, err = model.SetUserGroupMarkup(user.Id, 0)
				require.NoError(t, err)
				fresh, _ = gin.CreateTestContext(httptest.NewRecorder())
				ratio, err = service.ResolveUserGroupRatio(fresh, user.Id, "customer", "base")
				require.NoError(t, err)
				assert.Equal(t, 0.8, ratio.GroupRatio)
				if upgrade {
					var oldLog model.Log
					require.NoError(t, db.Where("content = ?", "historical top-up").First(&oldLog).Error)
					assert.Equal(t, 500000, oldLog.Quota)
				}
			})
		}
	}
}

func TestUserGroupMarkupExpressionAndRealtimeBilling(t *testing.T) {
	for _, path := range []string{"token expression", "fixed expression", "realtime", "failed request refund"} {
		t.Run(path, func(t *testing.T) {
			db := modelManagementDB(t, "sqlite", "")
			require.NoError(t, db.AutoMigrate(&model.UserGroupMarkup{}, &model.GroupUserRatio{}, &model.Token{}, &model.Log{}))
			previousBatch, previousConsume := common.BatchUpdateEnabled, common.LogConsumeEnabled
			common.BatchUpdateEnabled, common.LogConsumeEnabled = false, true
			t.Cleanup(func() { common.BatchUpdateEnabled, common.LogConsumeEnabled = previousBatch, previousConsume })
			user := model.User{Id: 780503, Username: "markup-billing", AffCode: "markup-billing", Quota: 1_000_000}
			require.NoError(t, db.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "markup-billing-token", Status: common.TokenStatusEnabled, RemainQuota: 1_000_000}
			require.NoError(t, db.Create(&token).Error)
			savedRatios := ratio_setting.GroupRatio2JSONString()
			t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(savedRatios)) })
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"markup":0.8}`))
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"markup-test":1}`))
			_, err := model.SetUserGroupMarkup(user.Id, 20)
			require.NoError(t, err)
			if path == "token expression" || path == "fixed expression" {
				expression := `tier("base", p * 2)`
				if path == "fixed expression" {
					expression = `tier("request", fixed(0.01))`
				}
				encoded, err := common.Marshal(map[string]string{"markup-test": expression})
				require.NoError(t, err)
				require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
					"billing_setting.billing_mode": `{"markup-test":"tiered_expr"}`,
					"billing_setting.billing_expr": string(encoded),
				}))
			}
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{UserId: user.Id, TokenId: token.Id, TokenKey: token.Key, UsingGroup: "markup", OriginModelName: "markup-test", ForcePreConsume: true, StartTime: time.Now(), ChannelMeta: &relaycommon.ChannelMeta{}, UserSetting: dto.UserSetting{BillingPreference: "wallet_only"}, BillingRequestInput: &billingexpr.RequestInput{}}
			info.PriceData, err = helper.ModelPriceHelper(ctx, info, 10000, &types.TokenCountMeta{})
			require.NoError(t, err)
			assert.Equal(t, 0.96, info.PriceData.GroupRatioInfo.GroupRatio)
			_, err = model.SetUserGroupMarkup(user.Id, 50)
			require.NoError(t, err)
			if path == "realtime" {
				usage := &dto.RealtimeUsage{}
				usage.InputTokenDetails.TextTokens = 1000
				quota, err := service.PreWssConsumeQuota(ctx, info, usage)
				require.NoError(t, err)
				assert.Equal(t, 960, quota)
				wallet, err := model.GetUserQuota(user.Id, true)
				require.NoError(t, err)
				assert.Equal(t, user.Quota-960, wallet)
				return
			}
			require.Nil(t, service.PreConsumeBilling(ctx, info.PriceData.QuotaToPreConsume, info))
			if path == "failed request refund" {
				info.Billing.Refund(ctx)
				require.EventuallyWithT(t, func(collect *assert.CollectT) {
					wallet, err := model.GetUserQuota(user.Id, true)
					assert.NoError(collect, err)
					assert.Equal(collect, user.Quota, wallet)
					var restoredToken model.Token
					assert.NoError(collect, db.First(&restoredToken, token.Id).Error)
					assert.Equal(collect, 1_000_000, restoredToken.RemainQuota)
				}, 5*time.Second, 10*time.Millisecond)
				return
			}
			service.PostTextConsumeQuota(ctx, info, &dto.Usage{PromptTokens: 5000, TotalTokens: 5000}, nil)
			wallet, err := model.GetUserQuota(user.Id, true)
			require.NoError(t, err)
			assert.Equal(t, user.Quota-4800, wallet)
		})
	}
}

func TestUserGroupMarkupAdminValidationAndReadFailures(t *testing.T) {
	db := modelManagementDB(t, "sqlite", "")
	require.NoError(t, db.AutoMigrate(&model.UserGroupMarkup{}, &model.GroupUserRatio{}))
	user := model.User{Id: 780502, Username: "markup-managed", Password: "fixture", Role: common.RoleCommonUser, AffCode: "markup-managed"}
	require.NoError(t, db.Create(&user).Error)
	for _, tc := range []struct {
		name, body string
		role       int
		want       bool
	}{
		{"anonymous", `{"percent":20}`, 0, false},
		{"regular user", `{"percent":20}`, common.RoleCommonUser, false},
		{"missing percentage", `{}`, common.RoleAdminUser, false},
		{"null percentage", `{"percent":null}`, common.RoleAdminUser, false},
		{"negative", `{"percent":-1}`, common.RoleAdminUser, false},
		{"over precision", `{"percent":20.001}`, common.RoleAdminUser, false},
		{"admin saves", `{"percent":20}`, common.RoleAdminUser, true},
		{"admin resets", `{"percent":0}`, common.RoleAdminUser, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set("id", 1)
			c.Set("role", tc.role)
			c.Params = gin.Params{{Key: "id", Value: "780502"}}
			c.Request = httptest.NewRequest(http.MethodPut, "/api/user/780502/group-markup", bytes.NewBufferString(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			UpdateUserGroupMarkup(c)
			var response struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.Equal(t, tc.want, response.Success, recorder.Body.String())
		})
	}
	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Order("id").Find(&audits).Error)
	require.Len(t, audits, 2)
	assert.Equal(t, "user.group_markup", audits[0].Other.Op.Action)
	assert.Equal(t, "user.group_markup", audits[1].Other.Op.Action)
	// Both endpoints apply the existing same-role administrative restriction.
	require.NoError(t, db.Model(&user).Update("role", common.RoleAdminUser).Error)
	for _, handler := range []gin.HandlerFunc{GetUserGroupMarkup, UpdateUserGroupMarkup} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("role", common.RoleAdminUser)
		c.Params = gin.Params{{Key: "id", Value: "780502"}}
		c.Request = httptest.NewRequest(http.MethodPut, "/api/user/780502/group-markup", bytes.NewBufferString(`{"percent":20}`))
		handler(c)
		var response struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		assert.False(t, response.Success)
	}
	// A missing configuration table represents an unavailable billing read.
	// Neither pricing nor pre-consume may silently charge the unmarked ratio.
	require.NoError(t, db.Migrator().DropTable(&model.UserGroupMarkup{}))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	_, err := helper.ModelPriceHelperPerCall(c, &relaycommon.RelayInfo{UserId: user.Id, UsingGroup: "default", OriginModelName: "gpt-4o"})
	require.Error(t, err)
}
