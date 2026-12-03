package types

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type Endpoint struct {
	URL  pulumi.StringOutput
	Host pulumi.StringOutput
	Port pulumi.StringOutput
}

type Credentials struct {
	AccessKey pulumi.StringOutput
	SecretKey pulumi.StringOutput
}

type Result struct {
	S3 Endpoint

	// PublicURL is where a client outside the cluster reaches the S3 API, empty where nothing
	// outside can.
	PublicURL pulumi.StringOutput

	Creds    Credentials
	Insecure pulumi.BoolOutput
	Deps     []pulumi.Resource

	// Buckets maps each bucket name from objectstorage config to the provisioned name in the backend
	Buckets map[string]string
}

// CORS lets pages served from other origins read a store's objects from a browser.
type CORS struct {
	// Origins are the pages' origins, such as https://app.example.com.
	Origins []string

	// Methods are the requests those pages may make, such as GET and HEAD.
	Methods []string

	// MaxAgeSeconds is how long a browser may keep the answer to a preflight. Zero leaves it to
	// the browser.
	MaxAgeSeconds int
}

// corsMethods are the methods a CORS rule may allow.
var corsMethods = map[string]bool{"GET": true, "HEAD": true, "PUT": true, "POST": true, "DELETE": true}

func (c CORS) Validate() error {
	if len(c.Origins) == 0 {
		return fmt.Errorf("origins must list at least one origin")
	}
	for i, o := range c.Origins {
		if o == "" {
			return fmt.Errorf("origins[%d] is empty", i)
		}
	}

	if len(c.Methods) == 0 {
		return fmt.Errorf("methods must list at least one method")
	}
	for i, m := range c.Methods {
		if !corsMethods[m] {
			return fmt.Errorf("methods[%d]: %q is not one of GET, HEAD, PUT, POST or DELETE", i, m)
		}
	}

	if c.MaxAgeSeconds < 0 {
		return fmt.Errorf("max age must not be negative")
	}

	return nil
}
