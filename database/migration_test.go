package database

import (
	"testing"

	"github.com/gotify/server/v3/model"
	"github.com/gotify/server/v3/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestMigration(t *testing.T) {
	suite.Run(t, &MigrationSuite{})
}

type MigrationSuite struct {
	suite.Suite
	tmpDir test.TmpDir
}

func (s *MigrationSuite) BeforeTest(suiteName, testName string) {
	s.tmpDir = test.NewTmpDir("gotify_migrationsuite")
	db, err := gorm.Open(sqlite.Open(s.tmpDir.Path("test_obsolete.db")), &gorm.Config{})
	assert.NoError(s.T(), err)
	sqlDB, err := db.DB()
	assert.NoError(s.T(), err)
	defer sqlDB.Close()

	assert.Nil(s.T(), db.Migrator().CreateTable(new(model.User)))
	assert.Nil(s.T(), db.Create(&model.User{
		Name:  "test_user",
		Admin: true,
	}).Error)

	// we should not be able to create applications by now
	assert.False(s.T(), db.Migrator().HasTable(new(model.Application)))
}

func (s *MigrationSuite) AfterTest(suiteName, testName string) {
	assert.Nil(s.T(), s.tmpDir.Clean())
}

func (s *MigrationSuite) TestMigration() {
	db, err := New("sqlite3", s.tmpDir.Path("test_obsolete.db"), "admin", "admin", 6, true, fixedNow)
	assert.Nil(s.T(), err)
	defer db.Close()

	assert.True(s.T(), db.DB.Migrator().HasTable(new(model.Application)))

	// a user already exist, not adding a new user
	if user, err := db.GetUserByName("admin"); assert.NoError(s.T(), err) {
		assert.Nil(s.T(), user)
	}

	// the old user should persist
	if user, err := db.GetUserByName("test_user"); assert.NoError(s.T(), err) {
		assert.Equal(s.T(), true, user.Admin)
	}

	// we should be able to create applications
	if user, err := db.GetUserByName("test_user"); assert.NoError(s.T(), err) {
		assert.Nil(s.T(), db.CreateApplication(&model.Application{
			Token:       "A1234",
			UserID:      user.ID,
			Description: "this is a test application",
			Name:        "test application",
		}))
	}
	if app, err := db.GetApplicationByToken("A1234"); assert.NoError(s.T(), err) {
		assert.Equal(s.T(), "test application", app.Name)
	}
}

func (s *MigrationSuite) TestMessageHistoryUpgrade() {
	t := s.T()
	path := s.tmpDir.Path("test_obsolete.db")
	old, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, old.Exec("CREATE TABLE messages (id integer PRIMARY KEY AUTOINCREMENT, application_id integer, message text, title text, priority integer, extras blob, date datetime)").Error)
	require.NoError(t, old.Exec("INSERT INTO messages (id, message) VALUES (42, 'existing')").Error)
	sqlDB, err := old.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	for range 2 {
		db, err := New("sqlite3", path, "admin", "admin", 6, true, fixedNow)
		require.NoError(t, err)
		msg, err := db.GetMessageByID(42)
		require.NoError(t, err)
		require.NotNil(t, msg)
		assert.Equal(t, "existing", msg.Message)
		assert.True(t, db.DB.Migrator().HasColumn(&model.Message{}, "deleted_at"))
		assert.True(t, db.DB.Migrator().HasIndex(&model.Message{}, "idx_messages_deleted_at"))
		db.Close()
	}
}
