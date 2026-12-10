package model

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func useChannelUsageDatabase(t *testing.T) {
	t.Helper()
	dialect := common.DatabaseType(os.Getenv("TEST_TASK_DB_DIALECT"))
	var driver gorm.Dialector
	switch dialect {
	case "", common.DatabaseTypeSQLite:
		dialect = common.DatabaseTypeSQLite
		driver = sqlite.Open(fmt.Sprintf("file:channel_usage_%d?mode=memory&cache=shared", time.Now().UnixNano()))
	case common.DatabaseTypeMySQL:
		require.NotEmpty(t, os.Getenv("TEST_MYSQL_DSN"))
		driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
	case common.DatabaseTypePostgreSQL:
		require.NotEmpty(t, os.Getenv("TEST_POSTGRES_DSN"))
		driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
	default:
		t.Fatalf("unsupported test dialect %q", dialect)
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Log{}, &Channel{}))
	previousDB, previousLogDB := DB, LOG_DB
	previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
	previousMemory := common.MemoryCacheEnabled
	DB, LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	common.MemoryCacheEnabled = false
	todayChannelUsageCache.Store(nil)
	initCol()
	t.Cleanup(func() {
		require.NoError(t, db.Migrator().DropTable(&Log{}, &Channel{}))
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		DB, LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMainType, previousLogType)
		common.MemoryCacheEnabled = previousMemory
		todayChannelUsageCache.Store(nil)
		initCol()
	})
	query := "SELECT version()"
	if dialect == common.DatabaseTypeSQLite {
		query = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(query).Scan(&version).Error)
	t.Logf("database: %s %s", dialect, version)
}

func TestGetTodayChannelUsageAggregatesConsumeLogsByChannel(t *testing.T) {
	useChannelUsageDatabase(t)
	now := time.Now()
	createdAt := now.Unix()
	startOfDay := time.Date(
		now.Year(),
		now.Month(),
		now.Day(),
		0, 0, 0, 0,
		now.Location(),
	)
	require.NoError(t, DB.Create(&Channel{Id: 1, Name: "primary"}).Error)
	require.NoError(t, DB.Create(&Channel{Id: 2, Name: "backup"}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		ChannelId:        1,
		Quota:            100,
		PromptTokens:     60,
		CompletionTokens: 40,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		ChannelId:        1,
		Quota:            25,
		PromptTokens:     10,
		CompletionTokens: 5,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		ChannelId:        2,
		Quota:            50,
		PromptTokens:     20,
		CompletionTokens: 10,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt: startOfDay.Unix() - 1,
		Type:      LogTypeConsume,
		ChannelId: 1,
		Quota:     999,
	}).Error)
	require.NoError(t, DB.Create(&Log{
		CreatedAt: createdAt,
		Type:      LogTypeError,
		ChannelId: 1,
		Quota:     500,
	}).Error)

	usage, err := GetTodayChannelUsage()
	require.NoError(t, err)
	require.Equal(t, now.Format("2006-01-02"), usage.Date)
	require.Equal(t, int64(3), usage.TotalCount)
	require.Equal(t, int64(175), usage.TotalQuota)
	require.Equal(t, int64(145), usage.TotalTokenUsed)
	require.Len(t, usage.Channels, 2)
	require.Equal(t, "primary", usage.Channels[0].ChannelName)
	require.Equal(t, int64(125), usage.Channels[0].Quota)
	require.Equal(t, int64(2), usage.Channels[0].Count)
	require.Equal(t, "backup", usage.Channels[1].ChannelName)
	require.Equal(t, int64(50), usage.Channels[1].Quota)
}

func TestTodayChannelUsageDoesNotAddQueryDeadline(t *testing.T) {
	useChannelUsageDatabase(t)

	require.NoError(t, DB.Create(&Log{Type: LogTypeConsume, CreatedAt: time.Now().Unix(), Quota: 100}).Error)
	var observedQuery, hasDeadline bool
	require.NoError(t, LOG_DB.Callback().Query().Before("gorm:query").Register("test_channel_usage_deadline", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" {
			observedQuery = true
			_, hasDeadline = tx.Statement.Context.Deadline()
		}
	}))
	t.Cleanup(func() { require.NoError(t, LOG_DB.Callback().Query().Remove("test_channel_usage_deadline")) })

	usage, err := GetTodayChannelUsage()

	require.NoError(t, err)
	assert.Equal(t, int64(100), usage.TotalQuota)
	assert.True(t, observedQuery)
	assert.False(t, hasDeadline)
}

func TestCachedTodayChannelUsageRefreshesExpiredSnapshot(t *testing.T) {
	useChannelUsageDatabase(t)
	require.NoError(t, DB.Create(&Log{Type: LogTypeConsume, CreatedAt: time.Now().Unix(), Quota: 100}).Error)
	first, err := GetCachedTodayChannelUsage(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(100), first.TotalQuota)
	require.NoError(t, DB.Create(&Log{Type: LogTypeConsume, CreatedAt: time.Now().Unix(), Quota: 25}).Error)
	cached, err := GetCachedTodayChannelUsage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(100), cached.TotalQuota)
	assert.Equal(t, first.UpdatedAt, cached.UpdatedAt)
	expired := *todayChannelUsageCache.Load()
	expired.expiresAt = time.Now().Add(-time.Second)
	todayChannelUsageCache.Store(&expired)
	refreshed, err := GetCachedTodayChannelUsage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(125), refreshed.TotalQuota)
	assert.Equal(t, int64(2), refreshed.TotalCount)
	// A new database handle represents a separately configured log database.
	LOG_DB = DB.Session(&gorm.Session{})
	require.NoError(t, DB.Create(&Log{Type: LogTypeConsume, CreatedAt: time.Now().Unix(), Quota: 10}).Error)
	isolated, err := GetCachedTodayChannelUsage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(135), isolated.TotalQuota)
	previousDay := *todayChannelUsageCache.Load()
	previousDay.day = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	todayChannelUsageCache.Store(&previousDay)
	require.NoError(t, DB.Create(&Log{Type: LogTypeConsume, CreatedAt: time.Now().Unix(), Quota: 15}).Error)
	today, err := GetCachedTodayChannelUsage(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(150), today.TotalQuota)
}

func TestCachedTodayChannelUsageSharesRefreshAfterViewerDisconnects(t *testing.T) {
	useChannelUsageDatabase(t)
	require.NoError(t, DB.Create(&Log{Type: LogTypeConsume, CreatedAt: time.Now().Unix(), Quota: 100}).Error)
	entered, release := make(chan struct{}), make(chan struct{})
	var queries atomic.Int32
	require.NoError(t, LOG_DB.Callback().Query().Before("gorm:query").Register("test_channel_usage", func(tx *gorm.DB) {
		if tx.Statement.Table == "logs" && queries.Add(1) == 1 {
			close(entered)
			<-release
		}
	}))
	t.Cleanup(func() { require.NoError(t, LOG_DB.Callback().Query().Remove("test_channel_usage")) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	disconnected := make(chan error, 1)
	go func() {
		_, err := GetCachedTodayChannelUsage(ctx)
		disconnected <- err
	}()
	<-entered
	cancel()
	require.ErrorIs(t, <-disconnected, context.Canceled)
	type result struct {
		usage *TodayChannelUsage
		err   error
	}
	viewer := make(chan result, 1)
	go func() {
		usage, err := GetCachedTodayChannelUsage(context.Background())
		viewer <- result{usage, err}
	}()
	close(release)
	observed := <-viewer
	require.NoError(t, observed.err)
	assert.Equal(t, int64(100), observed.usage.TotalQuota)
	assert.Equal(t, int32(1), queries.Load())
}
