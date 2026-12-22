package routes

import "campus-hive/backend-go/internal/openapi"

// documentMediaPaths documents the two-phase media upload contract:
//  1. POST grant  -> {uploadId, uploadUrl, method, headers, expiresAt, maxBytes}
//  2. PUT bytes to uploadUrl (public/media storage)
//  3. POST complete -> UploadView {status: PROCESSING (202) then READY (200 via GET),
//     url, width, height, ...} after the async processor finishes
//
// Ready uploads attach to posts via media[].mediaId. Avatars are NOT attached by
// complete: completion only validates and queues the asset. The profile is updated
// exclusively via PATCH /users/me {avatarMediaId} once status=READY (see users docs).
func documentMediaPaths(document *openapi.Document) {
	bearer := []map[string][]any{{"access-token": {}}}
	grantBody := map[string]any{
		"required": true,
		"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
			"type":     "object",
			"required": []string{"contentType", "sizeBytes", "purpose"},
			"properties": map[string]any{
				"contentType": map[string]any{"type": "string", "example": "image/jpeg"},
				"sizeBytes":   map[string]any{"type": "integer", "minimum": 1},
				"purpose":     map[string]any{"type": "string", "enum": []string{"AVATAR", "POST_IMAGE", "POST_VIDEO"}},
			},
		}}},
	}
	uploadIDBody := map[string]any{
		"required": true,
		"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
			"type":       "object",
			"required":   []string{"uploadId"},
			"properties": map[string]any{"uploadId": map[string]any{"type": "string", "format": "uuid"}},
		}}},
	}
	keyParam := []map[string]any{{
		"name": "key", "in": "path", "required": true,
		"description": "Opaque storage key returned by the upload grant.",
		"schema":      map[string]any{"type": "string"},
	}}
	idParam := []map[string]any{{
		"name": "id", "in": "path", "required": true,
		"schema": map[string]any{"type": "string", "format": "uuid"},
	}}

	addDocumentedPath(document, "/media/uploads", "post", openapi.Operation{
		Summary:     "Grant a media upload (phase 1)",
		Description: "Validates purpose/contentType/sizeBytes, reserves a MediaAsset (PENDING_UPLOAD), and returns where to PUT the raw bytes. Rate limited.",
		Tags:        []string{"media"}, Security: bearer,
		RequestBody: grantBody,
		Responses: map[string]any{
			"201": jsonResponse("Upload grant: uploadId, uploadUrl, method, headers, expiresAt, maxBytes, purpose, contentType."),
			"400": errorResponse("Validation (unknown fields, unsupported type, oversize)."),
			"429": errorResponse("Rate limit exceeded."),
		},
	})
	addDocumentedPath(document, "/media/uploads/{id}/complete", "post", openapi.Operation{
		Summary:     "Finalize upload (phase 2)",
		Description: "Verifies stored bytes against the declared size/type, extracts dimensions (and video duration), and moves the asset to READY. Returns the UploadView with url for attaching to posts.",
		Tags:        []string{"media"}, Security: bearer,
		Parameters: idParam,
		Responses: map[string]any{
			"200": jsonResponse("UploadView; status READY with url/thumbnailUrl, or FAILED with errorCode."),
			"400": errorResponse("Missing/mismatched bytes, or upload expired."),
			"404": errorResponse("Unknown upload."),
		},
	})
	addDocumentedPath(document, "/media/uploads/{id}", "get", openapi.Operation{
		Summary: "Get upload status (owner only)", Tags: []string{"media"}, Security: bearer,
		Parameters: idParam,
		Responses: map[string]any{
			"200": jsonResponse("UploadView."),
			"404": errorResponse("Unknown upload."),
		},
	})
	addDocumentedPath(document, "/media/uploads/{id}", "delete", openapi.Operation{
		Summary:     "Abort/delete upload (owner only)",
		Description: "Marks the asset purged and removes stored bytes. Post-attachment deletes are deferred by retention via ScheduleDelete.",
		Tags:        []string{"media"}, Security: bearer,
		Parameters: idParam,
		Responses: map[string]any{
			"200": jsonResponse("Upload deleted."),
			"404": errorResponse("Unknown upload."),
		},
	})
	addDocumentedPath(document, "/media-files/{key}", "get", openapi.Operation{
		Summary:     "Serve stored media bytes",
		Description: "Public route. Private-purpose assets require a valid signed URL (X-Forwarded-Proto aware); local storage also accepts authenticated PUT /media-storage/{key} during phase 2.",
		Tags:        []string{"media"},
		Parameters:  keyParam,
		Responses: map[string]any{
			"200": map[string]any{"description": "Raw media bytes with the stored Content-Type."},
			"403": errorResponse("Signed URL required or invalid."),
			"404": errorResponse("Unknown key."),
		},
	})

	addDocumentedPath(document, "/users/me/avatar-upload", "post", openapi.Operation{
		Summary: "Grant an avatar upload (purpose fixed to AVATAR)", Tags: []string{"media"}, Security: bearer,
		RequestBody: map[string]any{
			"required": true,
			"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
				"type":     "object",
				"required": []string{"contentType", "sizeBytes"},
				"properties": map[string]any{
					"contentType": map[string]any{"type": "string"},
					"sizeBytes":   map[string]any{"type": "integer", "minimum": 1},
				},
			}}},
		},
		Responses: map[string]any{"201": jsonResponse("Upload grant (purpose=AVATAR).")},
	})
	addDocumentedPath(document, "/users/me/avatar-upload/complete", "post", openapi.Operation{
		Summary: "Finalize avatar upload (validation only; does not change the profile)", Tags: []string{"media"}, Security: bearer,
		Description: "Marks the upload PROCESSING and queues the avatar transform. " +
			"Call GET /users/me/avatar-upload/{id} until status=READY, then attach it with " +
			"PATCH /users/me {\"avatarMediaId\": \"<uploadId>\"}. Completion never mutates User rows.",
		RequestBody: uploadIDBody,
		Responses: map[string]any{
			"200": jsonResponse("UploadView (asset already finalized or FAILED)."),
			"202": jsonResponse("UploadView with status=PROCESSING; poll GET until READY."),
			"400": errorResponse("Bytes missing/mismatched or malformed uploadId."),
			"410": errorResponse("Upload grant expired."),
		},
	})
	addDocumentedPath(document, "/users/me/avatar-upload/{id}", "get", openapi.Operation{
		Summary: "Get avatar upload status", Tags: []string{"media"}, Security: bearer,
		Parameters: idParam,
		Responses:  map[string]any{"200": jsonResponse("UploadView."), "404": errorResponse("Unknown upload.")},
	})
	addDocumentedPath(document, "/users/me/avatar-upload/{id}", "delete", openapi.Operation{
		Summary: "Delete avatar upload", Tags: []string{"media"}, Security: bearer,
		Parameters: idParam,
		Responses:  map[string]any{"200": jsonResponse("Upload deleted."), "404": errorResponse("Unknown upload.")},
	})
}
