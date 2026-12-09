// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package scim

import (
	"github.com/elimity-com/scim/optional"
	"github.com/elimity-com/scim/schema"
)

var UserSchema = schema.Schema{
	ID:          "urn:ietf:params:scim:schemas:core:2.0:User",
	Name:        optional.NewString("User"),
	Description: optional.NewString("User Account"),
	Attributes: []schema.CoreAttribute{
		schema.SimpleCoreAttribute(schema.SimpleStringParams(schema.StringParams{
			Name:       "userName",
			Required:   true,
			Uniqueness: schema.AttributeUniquenessServer(),
		})),
		schema.SimpleCoreAttribute(schema.SimpleStringParams(schema.StringParams{
			Description: optional.NewString("The name of the User, suitable for display to end-users."),
			Name:        "displayName",
		})),
		schema.ComplexCoreAttribute(schema.ComplexParams{
			Description: optional.NewString("Email addresses for the user."),
			MultiValued: true,
			Name:        "emails",
			SubAttributes: []schema.SimpleParams{
				schema.SimpleStringParams(schema.StringParams{
					Name: "value",
				}),
				schema.SimpleBooleanParams(schema.BooleanParams{
					Description: optional.NewString("Indicates the preferred email address."),
					Name:        "primary",
				}),
			},
		}),
		schema.SimpleCoreAttribute(schema.SimpleBooleanParams(schema.BooleanParams{
			Description: optional.NewString("A Boolean value indicating the User's administrative status."),
			Name:        "active",
		})),
	},
}
