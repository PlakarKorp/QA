// Copyright (c) 2026 PlakarKorp
// ISC License (see LICENSE)

package main

import "testing"

func TestSynopsis(t *testing.T) {
	for _, tc := range []struct{ name, doc, want string }{
		{"TestConnectorLifecycle", "TestConnectorLifecycle creates a store connector. Then it reads it.", "creates a store connector"},
		{"TestParity", "TestParity: every v1 scenario has a v2 scenario\nof the same name. It reads\nthe sources.", "every v1 scenario has a v2 scenario of the same name"},
		{"TestQuota", "TestQuota gets the quota, e.g. the default one, and sets it. More.", "gets the quota, e.g. the default one, and sets it"},
		{"TestFeed", "TestFeed reads the feed at mirror.example and finds s3 v1.2 in it", "reads the feed at mirror.example and finds s3 v1.2 in it"},
		{"TestOther", "Something else entirely. Second.", "Something else entirely"},
		{"TestUserRename", "TestUserRename renames anyone else's. The refusal is a 403.", "renames anyone else's"},
		{"TestPoll", "TestPoll answers (401). The real poll follows.", "answers (401)"},
		{"TestTick", "TestTick calls `finding`. Then more.", "calls `finding`"},
		{"TestAsk", "TestAsk asks: does it hold? It does.", "asks: does it hold?"},
		{"TestBang", "TestBang fails loudly! Then stops.", "fails loudly!"},
		{"TestEtc", "TestEtc lists a, b, etc. and more. Done.", "lists a, b, etc. and more"},
		{"TestConnectorTest", "TestConnectorTestOnRealConnector is a different test.", "TestConnectorTestOnRealConnector is a different test"},
		{"TestNoDoc", "", ""},
	} {
		if got := synopsis(tc.name, tc.doc); got != tc.want {
			t.Errorf("synopsis(%s, %q) = %q, want %q", tc.name, tc.doc, got, tc.want)
		}
	}
}

func TestSplitName(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"TestConnectorLifecycle", "connector lifecycle"},
		{"TestAuthRejectsBadKey", "auth rejects bad key"},
		{"TestURLParse", "URL parse"},
		{"TestS3Bucket", "s3 bucket"},
		{"TestJSONOutput", "JSON output"},
		{"TestOAuthFlow", "oauth flow"},
		{"TestURLPath", "URL path"},
		{"TestAnAPIKeyIssuedToAPerson", "an API key issued to a person"},
		{"TestRefusesASecondRoot", "refuses a second root"},
		{"TestKeepsTheACLs", "keeps the ACLs"},
		{"TestIDs", "IDs"},
		{"TestAs", "as"},
		{"TestBootstrap", "bootstrap"},
		{"TestAccount_Me", "account me"},
	} {
		if got := splitName(tc.name); got != tc.want {
			t.Errorf("splitName(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLabel(t *testing.T) {
	if got, want := label("TestQuota", "TestQuota: get and set a quota. Twice."), "quota: get and set a quota"; got != want {
		t.Errorf("label() = %q, want %q", got, want)
	}
	if got, want := label("TestAccountMe", ""), "account me"; got != want {
		t.Errorf("label() without a comment = %q, want %q", got, want)
	}
}
