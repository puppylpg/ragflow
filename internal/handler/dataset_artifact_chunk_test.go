//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"ragflow/internal/common"
	"ragflow/internal/engine"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service/dataset"
	"ragflow/internal/service/datasetartifact"
)

type compiledArtifactStore struct{ engine.DocEngine }

func (compiledArtifactStore) GetChunk(_ context.Context, _ string, id string, datasets []string) (any, error) {
	return map[string]any{
		"id": id, "kb_id": datasets[0], "doc_id": datasets[0],
		"type_kwd": "wiki_page", "compile_kwd": "wiki", "scope_kwd": "dataset", "available_int": 1,
		"content_with_weight": "# 人物", "source_doc_ids": []string{"d1", id},
	}, nil
}

func TestCompiledChunkRequiresEverySourceDocument(t *testing.T) {
	db := setupArtifactGraphDB(t)
	if err := db.AutoMigrate(&entity.Document{}); err != nil {
		t.Fatal(err)
	}
	const kbID = "22222222222242228222222222222222"
	insertArtifactGraphKB(t, db, kbID, "user-1")
	for _, id := range []string{"d1", "d2"} {
		if err := db.Create(&entity.Document{ID: id, KbID: kbID, CreatedBy: "user-1", UserID: "user-1", ParserConfig: entity.JSONMap{}}).Error; err != nil {
			t.Fatal(err)
		}
	}
	h := NewDatasetArtifactHandler(datasetartifact.NewWithEngine(compiledArtifactStore{}), dataset.NewDatasetService())
	for _, test := range []struct {
		id, query string
		code      int
	}{
		{"d2", "", int(common.CodeSuccess)},
		{"missing", "", int(common.CodeNotFound)},
		{"d2", "?limit=-1", int(common.CodeArgumentError)},
		{"d2", "?offset=abc", int(common.CodeArgumentError)},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/datasets/"+kbID+"/compilation/chunks/"+test.id+test.query, nil)
		c.Request = req.WithContext(permission.WithIdentity(req.Context(), "user-1", "user-1"))
		c.Set("user", &entity.User{ID: "user-1"})
		c.Params = gin.Params{{Key: "dataset_id", Value: kbID}, {Key: "chunk_id", Value: test.id}}
		h.GetCompiledChunk(c)
		var resp artifactGraphResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Code != test.code || strings.Contains(w.Body.String(), "人物") != (test.code == int(common.CodeSuccess)) {
			t.Fatalf("%s: response=%s err=%v", req.URL, w.Body, err)
		}
	}
}
