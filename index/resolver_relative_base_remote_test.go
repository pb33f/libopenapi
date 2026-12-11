// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: MIT

package index

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pb33f/go-yaml"
	"github.com/pb33f/libopenapi/utils"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

const sameNameRemoteBase = "https://same-name.test/"

// sameNameRemoteRolodex serves the files of sameNameFilesRolodex over HTTPS through RemoteURLHandler, and returns the
// rolodex with a lookup of its indexes by URL suffix.
func sameNameRemoteRolodex(t *testing.T) (*Rolodex, func(string) *SpecIndex) {
	t.Helper()
	files := map[string]string{
		"droplets/get_policy.yml": "operationId: getPolicy\nresponses:\n  '200':\n    $ref: 'responses/policy.yml'\n",
		"droplets/responses/policy.yml": "description: a response\ncontent:\n  application/json:\n    schema:\n" +
			"      properties:\n        policy:\n          $ref: '../models/policy_record.yml'\n",
		"droplets/models/policy_record.yml": "type: object\nproperties:\n  backup_policy:\n    allOf:\n" +
			"      - $ref: 'policy.yml'\n      - description: the policy\n  current_policy:\n    $ref: 'policy.yml'\n",
		"droplets/models/policy.yml": "type: object\nproperties:\n  plan:\n    type: string\n",
	}
	cfg := CreateOpenAPIIndexConfig()
	cfg.RemoteURLHandler = func(url string) (*http.Response, error) {
		body, ok := files[strings.TrimPrefix(url, sameNameRemoteBase)]
		if !ok {
			return nil, fmt.Errorf("unexpected url %q", url)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}

	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.0.3\ninfo:\n  title: same-name files\n  version: 1.0.0\n"+
		"paths:\n  /policy:\n    get:\n      $ref: '"+sameNameRemoteBase+"droplets/get_policy.yml'\n"), &root))
	rolodex := NewRolodex(cfg)
	remoteFS, err := NewRemoteFSWithConfig(cfg)
	require.NoError(t, err)
	rolodex.AddRemoteFS(sameNameRemoteBase, remoteFS)
	rolodex.SetRootNode(&root)
	require.NoError(t, rolodex.IndexTheRolodex(context.Background()))

	return rolodex, func(suffix string) *SpecIndex {
		for _, idx := range rolodex.GetIndexes() {
			if strings.HasSuffix(idx.GetSpecAbsolutePath(), suffix) {
				return idx
			}
		}
		t.Fatalf("no index for %s", suffix)
		return nil
	}
}

func TestResolver_RelativeRefInCopiedRemoteContentUsesItsOwnURL(t *testing.T) {
	_, indexFor := sameNameRemoteRolodex(t)

	NewResolver(indexFor("droplets/responses/policy.yml")).Resolve()
	operation := NewResolver(indexFor("droplets/get_policy.yml"))
	operation.Resolve()

	assert.Empty(t, operation.GetCircularReferences(), "no file refers back to itself")
	assert.Empty(t, operation.GetResolvingErrors())
}

func TestResolver_BaseReferenceForNode_UsesTheOwningURL(t *testing.T) {
	_, indexFor := sameNameRemoteRolodex(t)
	response := indexFor("droplets/responses/policy.yml")
	record := indexFor("droplets/models/policy_record.yml")
	recordValue := utils.GetRefValueNode(findMappingWithRef(record.GetRootNode(), "policy.yml"))
	require.NotNil(t, recordValue)

	responseRef := &Reference{FullDefinition: response.GetSpecAbsolutePath()}
	base := NewResolver(response).baseReferenceForNode(responseRef, recordValue)
	assert.Equal(t, sameNameRemoteBase+"droplets/models/policy_record.yml", base.FullDefinition)
}
