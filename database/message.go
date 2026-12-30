package database

import (
	"time"

	"github.com/gotify/server/v3/model"
	"gorm.io/gorm"
)

// GetMessageByID returns the messages for the given id or nil.
func (d *GormDatabase) GetMessageByID(id uint) (*model.Message, error) {
	msg := new(model.Message)
	err := d.DB.Find(msg, id).Error
	if err == gorm.ErrRecordNotFound {
		err = nil
	}
	if msg.ID == id {
		return msg, err
	}
	return nil, err
}

// CreateMessage creates a message.
func (d *GormDatabase) CreateMessage(message *model.Message) error {
	return d.DB.Create(message).Error
}

// GetMessagesByUser returns all messages from a user.
func (d *GormDatabase) GetMessagesByUser(userID uint) ([]*model.Message, error) {
	var messages []*model.Message
	err := d.DB.Joins("JOIN applications ON applications.user_id = ?", userID).
		Where("messages.application_id = applications.id").Order("messages.id desc").Find(&messages).Error
	if err == gorm.ErrRecordNotFound {
		err = nil
	}
	return messages, err
}

// GetMessagesByUserSince returns limited messages from a user.
// If since is 0 it will be ignored.
func (d *GormDatabase) GetMessagesByUserSince(userID uint, limit int, since uint) ([]*model.Message, error) {
	var messages []*model.Message
	db := d.DB.Joins("JOIN applications ON applications.user_id = ?", userID).
		Where("messages.application_id = applications.id").Order("messages.id desc").Limit(limit)
	if since != 0 {
		db = db.Where("messages.id < ?", since)
	}
	err := db.Find(&messages).Error
	if err == gorm.ErrRecordNotFound {
		err = nil
	}
	return messages, err
}

// GetMessagesByApplication returns all messages from an application.
func (d *GormDatabase) GetMessagesByApplication(tokenID uint) ([]*model.Message, error) {
	var messages []*model.Message
	err := d.DB.Where("application_id = ?", tokenID).Order("messages.id desc").Find(&messages).Error
	if err == gorm.ErrRecordNotFound {
		err = nil
	}
	return messages, err
}

// GetMessagesByApplicationSince returns limited messages from an application.
// If since is 0 it will be ignored.
func (d *GormDatabase) GetMessagesByApplicationSince(appID uint, limit int, since uint) ([]*model.Message, error) {
	var messages []*model.Message
	db := d.DB.Where("application_id = ?", appID).Order("messages.id desc").Limit(limit)
	if since != 0 {
		db = db.Where("messages.id < ?", since)
	}
	err := db.Find(&messages).Error
	if err == gorm.ErrRecordNotFound {
		err = nil
	}
	return messages, err
}

// DeleteMessageByID moves an active message to history.
func (d *GormDatabase) DeleteMessageByID(id uint) error {
	return d.softDeleteMessages(d.DB.Where("id = ?", id))
}

// DeleteMessagesByApplication moves an application's active messages to history.
func (d *GormDatabase) DeleteMessagesByApplication(applicationID uint) error {
	return d.softDeleteMessages(d.DB.Where("application_id = ?", applicationID))
}

// DeleteMessagesByUser moves a user's active messages to history.
func (d *GormDatabase) DeleteMessagesByUser(userID uint) error {
	return d.softDeleteMessages(d.userMessages(userID))
}

func (d *GormDatabase) userMessages(userID uint) *gorm.DB {
	apps := d.DB.Model(&model.Application{}).Select("id").Where("user_id = ?", userID)
	return d.DB.Where("application_id IN (?)", apps)
}

func (d *GormDatabase) softDeleteMessages(query *gorm.DB) error {
	// GORM's default scope excludes previous deletions, preserving their original deadline.
	return query.Model(&model.Message{}).UpdateColumn("deleted_at", d.DB.NowFunc().UTC()).Error
}

func (d *GormDatabase) history(userID uint) *gorm.DB {
	return d.userMessages(userID).Unscoped().Model(&model.Message{}).Where("deleted_at IS NOT NULL")
}

// GetDeletedMessagesByUserSince returns history using the same ID cursor as active messages.
func (d *GormDatabase) GetDeletedMessagesByUserSince(userID uint, limit int, since uint) ([]*model.Message, error) {
	var messages []*model.Message
	query := d.history(userID).Order("id DESC").Limit(limit)
	if since != 0 {
		query = query.Where("id < ?", since)
	}
	err := query.Find(&messages).Error
	return messages, err
}

// RestoreMessage clears the deletion marker only if the message is still in this user's history.
func (d *GormDatabase) RestoreMessage(userID, id uint) (bool, error) {
	result := d.history(userID).Where("id = ?", id).UpdateColumn("deleted_at", nil)
	return result.RowsAffected > 0, result.Error
}

// PurgeMessage permanently removes a message only if it is still in this user's history.
func (d *GormDatabase) PurgeMessage(userID, id uint) (bool, error) {
	result := d.history(userID).Where("id = ?", id).Delete(&model.Message{})
	return result.RowsAffected > 0, result.Error
}

// PruneMessages permanently removes messages deleted at or before the cutoff.
func (d *GormDatabase) PruneMessages(cutoff time.Time) error {
	return d.DB.Unscoped().Where("deleted_at IS NOT NULL AND deleted_at <= ?", cutoff.UTC()).Delete(&model.Message{}).Error
}
