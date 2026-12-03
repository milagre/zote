package objectstorage_test

import (
	"testing"

	"github.com/milagre/zote/pulumi/svc/objectstorage"
)

func TestCORS_Validate_ok(t *testing.T) {
	t.Parallel()

	c := objectstorage.CORS{Origins: []string{"https://my-app.example.com"}, Methods: []string{"GET", "HEAD"}, MaxAgeSeconds: 3600}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestCORS_Validate_errors(t *testing.T) {
	t.Parallel()

	cases := map[string]objectstorage.CORS{
		"no origins":       {Methods: []string{"GET"}},
		"blank origin":     {Origins: []string{""}, Methods: []string{"GET"}},
		"no methods":       {Origins: []string{"https://my-app.example.com"}},
		"unknown method":   {Origins: []string{"https://my-app.example.com"}, Methods: []string{"PATCH"}},
		"negative max age": {Origins: []string{"https://my-app.example.com"}, Methods: []string{"GET"}, MaxAgeSeconds: -1},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if err := c.Validate(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
