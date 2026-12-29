//go:build linux || darwin

package plugin

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gotify/server/v3/model"
	"github.com/gotify/server/v3/plugin/testing/mock"
	"github.com/gotify/server/v3/test/testdb"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type associationLookupDB struct {
	*testdb.Database
	err error
}

func (d *associationLookupDB) GetApplicationByID(id uint) (*model.Application, error) {
	if d.err != nil {
		return nil, d.err
	}
	return d.Database.GetApplicationByID(id)
}

type associationNotifier struct{ messages chan *model.MessageExternal }

func (n *associationNotifier) Notify(_ uint, msg *model.MessageExternal) { n.messages <- msg }

func TestMessengerReinstallRecoversMissingApplication(t *testing.T) {
	db := testdb.NewDBWithDefaultUser(t)
	defer db.Close()
	notifier := &associationNotifier{messages: make(chan *model.MessageExternal, 1)}
	manager, err := NewManager(db, "", nil, notifier)
	require.NoError(t, err)
	require.NoError(t, manager.LoadPlugin(new(mock.Plugin)))
	require.NoError(t, manager.InitializeForUserID(1))
	original, err := db.GetPluginConfByUserAndPath(1, mock.ModulePath)
	require.NoError(t, err)
	require.NotZero(t, original.ApplicationID)

	// Starting without the plugin makes its application removable.
	_, err = NewManager(db, "", nil, notifier)
	require.NoError(t, err)
	old, err := db.GetApplicationByID(original.ApplicationID)
	require.NoError(t, err)
	require.NotNil(t, old)
	require.False(t, old.Internal)
	require.NoError(t, db.DeleteApplicationByID(old.ID))

	reinstalled, err := NewManager(db, "", nil, notifier)
	require.NoError(t, err)
	require.NoError(t, reinstalled.LoadPlugin(new(mock.Plugin)))
	require.NoError(t, reinstalled.InitializeForUserID(1))
	restored, err := db.GetPluginConfByUserAndPath(1, mock.ModulePath)
	require.NoError(t, err)
	require.Equal(t, original.ID, restored.ID)
	require.Equal(t, original.Token, restored.Token)
	require.Equal(t, original.Config, restored.Config)
	require.Equal(t, original.Enabled, restored.Enabled)
	require.NotEqual(t, old.ID, restored.ApplicationID)
	app, err := db.GetApplicationByID(restored.ApplicationID)
	require.NoError(t, err)
	require.NotNil(t, app)
	require.True(t, app.Internal)
	require.Equal(t, original.UserID, app.UserID)

	instance, err := reinstalled.Instance(restored.ID)
	require.NoError(t, err)
	go instance.(*mock.PluginInstance).TriggerMessage()
	select {
	case delivered := <-notifier.messages:
		require.Equal(t, app.ID, delivered.ApplicationID)
		require.NotZero(t, delivered.ID)
		messages, err := db.GetMessagesByUser(1)
		require.NoError(t, err)
		require.Len(t, messages, 1)
		require.Equal(t, delivered.ID, messages[0].ID)
	case <-time.After(5 * time.Second):
		t.Fatal("notification not delivered")
	}

	// This invokes the existing-association branch on the same manager.
	require.NoError(t, reinstalled.InitializeForUserID(1))
	again, err := db.GetPluginConfByUserAndPath(1, mock.ModulePath)
	require.NoError(t, err)
	require.Equal(t, app.ID, again.ApplicationID)
	apps, err := db.GetApplicationsByUser(1)
	require.NoError(t, err)
	require.Len(t, apps, 1)
}

func TestMessengerRecoveryDatabaseFailures(t *testing.T) {
	for _, failure := range []string{"lookup", "insert", "update"} {
		t.Run(failure, func(t *testing.T) {
			base := testdb.NewDBWithDefaultUser(t)
			defer base.Close()
			require.NoError(t, base.CreatePluginConf(&model.PluginConf{UserID: 1, ModulePath: mock.ModulePath, Token: "review", ApplicationID: 999}))
			db := &associationLookupDB{Database: base}
			sentinel := errors.New("injected lookup")
			switch failure {
			case "lookup":
				db.err = sentinel
			case "insert":
				require.NoError(t, base.DB.Exec("CREATE TRIGGER fail_application BEFORE INSERT ON applications BEGIN SELECT RAISE(ABORT, 'injected insert'); END").Error)
			case "update":
				require.NoError(t, base.DB.Exec("CREATE TRIGGER fail_association BEFORE UPDATE OF application_id ON plugin_confs BEGIN SELECT RAISE(ABORT, 'injected update'); END").Error)
			}
			manager, err := NewManager(db, "", nil, nil)
			require.NoError(t, err)
			require.NoError(t, manager.LoadPlugin(new(mock.Plugin)))
			err = manager.InitializeForUserID(1)
			if failure == "lookup" {
				require.ErrorIs(t, err, sentinel)
			} else {
				require.ErrorContains(t, err, "injected "+failure)
			}
			conf, err := base.GetPluginConfByUserAndPath(1, mock.ModulePath)
			require.NoError(t, err)
			require.Equal(t, uint(999), conf.ApplicationID)
			apps, err := base.GetApplicationsByUser(1)
			require.NoError(t, err)
			require.Empty(t, apps)
			require.False(t, manager.HasInstance(conf.ID))
		})
	}
}

func TestRecoveryDeletedConfigurationRollsBackApplication(t *testing.T) {
	db := testdb.NewDBWithDefaultUser(t)
	defer db.Close()
	app := &model.Application{UserID: 1, Token: "review-rollback", Name: "review"}
	err := db.CreateApplicationForPlugin(app, &model.PluginConf{ID: 999})
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)
	apps, err := db.GetApplicationsByUser(1)
	require.NoError(t, err)
	require.Empty(t, apps)
}

func TestConcurrentMessengerRecoveryUsesOneApplication(t *testing.T) {
	db := testdb.NewDBWithDefaultUser(t)
	defer db.Close()
	require.NoError(t, db.CreatePluginConf(&model.PluginConf{UserID: 1, ModulePath: mock.ModulePath, Token: "review", ApplicationID: 999}))
	manager, err := NewManager(db, "", nil, nil)
	require.NoError(t, err)
	require.NoError(t, manager.LoadPlugin(new(mock.Plugin)))
	var start sync.WaitGroup
	start.Add(1)
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { start.Wait(); results <- manager.InitializeForUserID(1) }()
	}
	start.Done()
	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("initialization timed out")
		}
	}
	apps, err := db.GetApplicationsByUser(1)
	require.NoError(t, err)
	require.Len(t, apps, 1)
	conf, err := db.GetPluginConfByUserAndPath(1, mock.ModulePath)
	require.NoError(t, err)
	require.Equal(t, apps[0].ID, conf.ApplicationID)
}
