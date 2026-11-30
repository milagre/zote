package zormtest

import (
	"time"
)

type Account struct {
	ID       string
	Created  time.Time
	Modified *time.Time

	Company      string
	ContactEmail string

	Users []*User
}

type User struct {
	ID       string
	Created  time.Time
	Modified *time.Time

	AccountID string
	Account   *Account

	AddressID *string
	Address   *UserAddress

	Auths []*UserAuth
	// Logins are the same auths as Auths under a second relation, so a find can include two
	// lists of one parent at once.
	Logins []*UserAuth

	FirstName string
}

type UserAuth struct {
	ID       string
	Created  time.Time
	Modified *time.Time

	UserID string
	User   *User

	Provider string
	Data     string
}

type UserAddress struct {
	ID       string
	Created  time.Time
	Modified *time.Time

	Street string
	City   string
	State  string
}

type IDsOnly struct {
	ID string
}

type GUID struct {
	ID string
}
