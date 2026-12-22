package routes

import "campus-hive/backend-go/internal/openapi"

func documentModerationPaths(document *openapi.Document) {
	bearer := []map[string][]any{{"access-token": {}}}
	createReportBody := map[string]any{
		"required": true,
		"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
			"type":     "object",
			"required": []string{"targetType", "targetId", "reason"},
			"properties": map[string]any{
				"targetType": map[string]any{"type": "string", "enum": []string{"USER", "POST", "COMMENT", "COMMUNITY", "EVENT", "MESSAGE"}},
				"targetId":   map[string]any{"type": "string", "format": "uuid"},
				"reason":     map[string]any{"type": "string", "minLength": 3, "maxLength": 500},
				"details":    map[string]any{"type": "string", "maxLength": 2000},
			},
		}}},
	}
	resolveReportBody := map[string]any{
		"required": true,
		"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
			"type":     "object",
			"required": []string{"status", "resolution"},
			"properties": map[string]any{
				"status":     map[string]any{"type": "string", "enum": []string{"REVIEWED", "ACTIONED", "DISMISSED"}},
				"resolution": map[string]any{"type": "string", "minLength": 3, "maxLength": 2000},
			},
		}}},
	}
	suspendUserBody := map[string]any{
		"required": true,
		"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{
			"type":     "object",
			"required": []string{"reason"},
			"properties": map[string]any{
				"reason": map[string]any{"type": "string", "minLength": 3, "maxLength": 2000},
			},
		}}},
	}

	addDocumentedPath(document, "/reports", "post", openapi.Operation{
		Summary:     "Create a moderation report",
		Tags:        []string{"moderation"},
		Security:    bearer,
		RequestBody: createReportBody,
		Responses: map[string]any{
			"201": jsonResponse("Report created."),
			"400": errorResponse("Invalid report."),
			"401": errorResponse("Missing or invalid access token."),
			"404": errorResponse("Report target not found."),
			"409": errorResponse("An open report already exists."),
			"500": errorResponse("Unable to create the report."),
		},
	})
	addDocumentedPath(document, "/moderation/reports", "get", openapi.Operation{
		Summary:     "List moderation reports visible to the moderator",
		Description: "Global moderators see all reports. University STAFF, ADMIN, or MODERATOR memberships see reports only for active users or content associated with their active universities. Message reports are global-moderator-only because conversations have no university association.",
		Tags:        []string{"moderation"},
		Security:    bearer,
		Parameters: []map[string]any{
			{"name": "status", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"OPEN", "REVIEWED", "ACTIONED", "DISMISSED"}}},
		},
		Responses: map[string]any{
			"200": jsonResponse("Report queue."),
			"401": errorResponse("Missing or invalid access token."),
			"403": errorResponse("Active global moderator or active university STAFF, ADMIN, or MODERATOR membership required."),
			"500": errorResponse("Unable to verify current moderator permissions or list reports."),
		},
	})
	addDocumentedPath(document, "/moderation/reports/{id}", "patch", openapi.Operation{
		Summary:     "Resolve a moderation report",
		Description: "Requires a current global moderator role or an active university STAFF, ADMIN, or MODERATOR membership at the report target's university. Message reports require a global moderator.",
		Tags:        []string{"moderation"},
		Security:    bearer,
		Parameters:  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}}},
		RequestBody: resolveReportBody,
		Responses: map[string]any{
			"200": jsonResponse("Resolved report."),
			"400": errorResponse("Invalid resolution."),
			"401": errorResponse("Missing or invalid access token."),
			"403": errorResponse("Active global moderator or active university STAFF, ADMIN, or MODERATOR membership for the target university required."),
			"404": errorResponse("Report not found."),
			"500": errorResponse("Unable to verify current moderator permissions or resolve the report."),
		},
	})
	addDocumentedPath(document, "/moderation/users/{id}/suspend", "post", openapi.Operation{
		Summary:     "Suspend a user and revoke active sessions",
		Description: "University-scoped moderators may suspend only an active user with an active membership in one of their active universities. Already inactive or missing users return 404.",
		Tags:        []string{"moderation"},
		Security:    bearer,
		Parameters:  []map[string]any{{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string", "format": "uuid"}}},
		RequestBody: suspendUserBody,
		Responses: map[string]any{
			"200": jsonResponse("User suspended."),
			"400": errorResponse("Invalid suspension."),
			"401": errorResponse("Missing or invalid access token."),
			"403": errorResponse("Active global moderator or active university STAFF, ADMIN, or MODERATOR membership for the target university required."),
			"404": errorResponse("User not found or inactive."),
			"500": errorResponse("Internal error. If realtime disconnection failed, suspension was already committed and account access remains blocked."),
		},
	})
}

func jsonBody(ref string) map[string]any {
	return map[string]any{
		"required": true,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{"$ref": "#/components/schemas/" + ref},
			},
		},
	}
}

func jsonResponse(description string) map[string]any {
	return map[string]any{
		"description": description,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"success": map[string]any{"type": "boolean"},
						"data":    map[string]any{},
					},
					"required": []any{"success", "data"},
				},
			},
		},
	}
}

func errorResponse(description string) map[string]any {
	return map[string]any{
		"description": description,
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"success": map[string]any{"type": "boolean", "enum": []any{false}},
						"error": map[string]any{
							"type":     "object",
							"required": []any{"code", "message"},
							"properties": map[string]any{
								"code":    map[string]any{"type": "string"},
								"message": map[string]any{"type": "string"},
								"details": map[string]any{},
							},
						},
					},
					"required": []any{"success", "error"},
				},
			},
		},
	}
}

func addDocumentedPath(document *openapi.Document, path, method string, operation openapi.Operation) {
	if len(operation.Security) > 0 {
		if operation.Responses == nil {
			operation.Responses = make(map[string]any)
		}
		if _, documented := operation.Responses["401"]; !documented {
			operation.Responses["401"] = errorResponse("Missing or invalid access token.")
		}
	}
	document.AddPath(path, method, operation)
}

func documentAuthPaths(document *openapi.Document) {
	bearer := []map[string][]any{{"access-token": {}}}

	addDocumentedPath(document, "/auth/register", "post", openapi.Operation{
		Summary:     "Register a new account (does not authenticate)",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("RegisterRequest"),
		Responses: map[string]any{
			"201": jsonResponse("Account created; verification email sent."),
			"400": errorResponse("Validation failed."),
			"409": errorResponse("Email already registered."),
		},
	})
	addDocumentedPath(document, "/auth/login", "post", openapi.Operation{
		Summary:     "Authenticate and receive access + refresh tokens",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("LoginRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Authenticated."),
			"401": errorResponse("Invalid credentials."),
			"429": errorResponse("Too many requests."),
		},
	})
	addDocumentedPath(document, "/auth/refresh", "post", openapi.Operation{
		Summary:     "Rotate refresh token and receive new credentials",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("RefreshTokenRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Rotated."),
			"401": errorResponse("Revoked, reused or expired refresh token."),
		},
	})
	addDocumentedPath(document, "/auth/logout", "post", openapi.Operation{
		Summary:     "Revoke the current refresh-token session",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("RefreshTokenRequest"),
		Responses:   map[string]any{"200": jsonResponse("Session revoked.")},
	})
	addDocumentedPath(document, "/auth/password/change", "post", openapi.Operation{
		Summary:     "Change password (invalidates all sessions)",
		Tags:        []string{"auth"},
		Security:    bearer,
		RequestBody: jsonBody("PasswordChangeRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Password changed."),
			"401": errorResponse("Missing, invalid or wrong credentials."),
		},
	})
	addDocumentedPath(document, "/auth/password/reset/request", "post", openapi.Operation{
		Summary:     "Request a password reset email (generic response)",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("EmailRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Request accepted."),
			"429": errorResponse("Too many requests."),
		},
	})
	addDocumentedPath(document, "/auth/password/reset/confirm", "post", openapi.Operation{
		Summary:     "Reset password with a valid reset token",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("PasswordResetConfirmRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Password reset."),
			"400": errorResponse("Token invalid or expired."),
		},
	})
	addDocumentedPath(document, "/auth/email/verify/request", "post", openapi.Operation{
		Summary:     "Request an email verification message",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("EmailRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Request accepted."),
			"429": errorResponse("Too many requests."),
		},
	})
	addDocumentedPath(document, "/auth/email/verify/confirm", "post", openapi.Operation{
		Summary:     "Confirm email verification with a valid token",
		Tags:        []string{"auth"},
		RequestBody: jsonBody("TokenRequest"),
		Responses: map[string]any{
			"200": jsonResponse("Email verified."),
			"400": errorResponse("Token invalid or expired."),
		},
	})
}

func documentUserPaths(document *openapi.Document) {
	bearer := []map[string][]any{{"access-token": {}}}

	addDocumentedPath(document, "/users/me", "get", openapi.Operation{
		Summary:   "Get the authenticated user profile",
		Tags:      []string{"users"},
		Security:  bearer,
		Responses: map[string]any{"200": jsonResponse("Current user profile."), "401": errorResponse("Missing or invalid access token.")},
	})
	addDocumentedPath(document, "/users/me", "patch", openapi.Operation{
		Summary:     "Update displayName, bio, username, messagingPrivacy, avatarUrl, or avatarMediaId",
		Tags:        []string{"users"},
		Security:    bearer,
		RequestBody: jsonBody("UpdateProfileRequest"),
		Description: "Canonical avatar update endpoint. Send avatarMediaId (UUID of a READY " +
			"AVATAR upload owned by the caller; the id returned by POST /users/me/avatar-upload/complete) " +
			"or avatarUrl (legacy direct URL) — never both. Replacing the avatar schedules the " +
			"previous media asset for purge; avatarUrl and avatarMediaId are cleared together.",
		Responses: map[string]any{"200": jsonResponse("Updated profile."), "401": errorResponse("Missing or invalid access token."), "422": errorResponse("avatarMediaId is not a READY avatar upload owned by the caller.")},
	})
}

func documentUniversityPaths(document *openapi.Document) {
	bearer := []map[string][]any{{"access-token": {}}}

	// Universities
	addDocumentedPath(document, "/universities", "get", openapi.Operation{
		Summary: "List active universities", Tags: []string{"universities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated universities."), "401": errorResponse("Unauthorized.")},
	})
	addDocumentedPath(document, "/universities/{slug}", "get", openapi.Operation{
		Summary: "University detail by slug", Tags: []string{"universities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("University detail."), "404": errorResponse("Not found.")},
	})
	addDocumentedPath(document, "/universities/{slug}/communities", "get", openapi.Operation{
		Summary: "List university communities (visibility-filtered)", Tags: []string{"universities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated communities."), "404": errorResponse("University not found.")},
	})
	addDocumentedPath(document, "/universities/{slug}/posts", "get", openapi.Operation{
		Summary: "List university posts (members only)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated posts."), "403": errorResponse("Not a member."), "404": errorResponse("University not found.")},
	})

	// Campus identity
	addDocumentedPath(document, "/users/me/university", "get", openapi.Operation{
		Summary: "Get active university membership", Tags: []string{"universities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Membership."), "404": errorResponse("No active membership.")},
	})
	addDocumentedPath(document, "/users/me/university", "post", openapi.Operation{
		Summary: "Join or switch university", Tags: []string{"universities"}, Security: bearer,
		RequestBody: jsonBody("JoinUniversityRequest"),
		Responses:   map[string]any{"200": jsonResponse("Membership."), "400": errorResponse("Validation error."), "404": errorResponse("University not found.")},
	})
	addDocumentedPath(document, "/users/me/university", "patch", openapi.Operation{
		Summary: "Switch primary university", Tags: []string{"universities"}, Security: bearer,
		RequestBody: jsonBody("JoinUniversityRequest"),
		Responses:   map[string]any{"200": jsonResponse("Membership."), "400": errorResponse("Validation error."), "404": errorResponse("University not found.")},
	})

	// Communities
	addDocumentedPath(document, "/communities", "post", openapi.Operation{
		Summary: "Create a community in your university", Tags: []string{"communities"}, Security: bearer,
		RequestBody: jsonBody("CreateCommunityRequest"),
		Responses:   map[string]any{"201": jsonResponse("Community."), "400": errorResponse("Validation."), "403": errorResponse("Forbidden."), "409": errorResponse("Slug conflict.")},
	})
	addDocumentedPath(document, "/communities/{id}", "get", openapi.Operation{
		Summary: "Community detail (visibility-enforced)", Tags: []string{"communities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{community, myMembership}."), "403": errorResponse("Forbidden."), "404": errorResponse("Not found.")},
	})
	addDocumentedPath(document, "/communities/{id}", "patch", openapi.Operation{
		Summary: "Update community (owner only)", Tags: []string{"communities"}, Security: bearer,
		RequestBody: jsonBody("UpdateCommunityRequest"),
		Responses:   map[string]any{"200": jsonResponse("Updated community."), "403": errorResponse("Forbidden."), "409": errorResponse("Slug conflict.")},
	})
	addDocumentedPath(document, "/communities/{id}", "delete", openapi.Operation{
		Summary: "Deactivate community (owner only)", Tags: []string{"communities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Community view."), "403": errorResponse("Forbidden.")},
	})
	addDocumentedPath(document, "/communities/{id}/join", "post", openapi.Operation{
		Summary: "Join a community", Tags: []string{"communities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Member view."), "403": errorResponse("Private/banned/not a uni member.")},
	})
	addDocumentedPath(document, "/communities/{id}/leave", "delete", openapi.Operation{
		Summary: "Leave a community", Tags: []string{"communities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{left: bool}."), "400": errorResponse("Owner cannot leave.")},
	})
	addDocumentedPath(document, "/communities/{id}/members", "get", openapi.Operation{
		Summary: "List community members", Tags: []string{"communities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated members."), "403": errorResponse("Visibility restriction.")},
	})
	addDocumentedPath(document, "/communities/{id}/members/{userId}", "patch", openapi.Operation{
		Summary: "Update member role (owner only)", Tags: []string{"communities"}, Security: bearer,
		RequestBody: jsonBody("UpdateMemberRoleRequest"),
		Responses:   map[string]any{"200": jsonResponse("Member view."), "400": errorResponse("Owner role immutable."), "403": errorResponse("Forbidden.")},
	})
	addDocumentedPath(document, "/communities/{id}/members/{userId}", "delete", openapi.Operation{
		Summary: "Remove (ban) a member", Tags: []string{"communities"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Banned member view."), "403": errorResponse("Forbidden.")},
	})
	addDocumentedPath(document, "/communities/{id}/posts", "get", openapi.Operation{
		Summary: "List community posts", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated posts."), "403": errorResponse("Private community.")},
	})

	// Follow/block
	addDocumentedPath(document, "/users/{id}/follow", "post", openapi.Operation{
		Summary: "Follow a user (idempotent)", Tags: []string{"users"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{following: true}."), "400": errorResponse("Self-follow."), "403": errorResponse("Blocked."), "404": errorResponse("User not found.")},
	})
	addDocumentedPath(document, "/users/{id}/follow", "delete", openapi.Operation{
		Summary: "Unfollow a user (idempotent)", Tags: []string{"users"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{following: false}.")},
	})
	addDocumentedPath(document, "/users/{id}/followers", "get", openapi.Operation{
		Summary: "List followers (blocked users excluded)", Tags: []string{"users"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated followers.")},
	})
	addDocumentedPath(document, "/users/{id}/following", "get", openapi.Operation{
		Summary: "List following (blocked users excluded)", Tags: []string{"users"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated following.")},
	})
	addDocumentedPath(document, "/users/{id}/block", "post", openapi.Operation{
		Summary: "Block a user (severs follows both ways)", Tags: []string{"users"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{blocked: true}."), "400": errorResponse("Self-block."), "404": errorResponse("User not found.")},
	})
	addDocumentedPath(document, "/users/{id}/block", "delete", openapi.Operation{
		Summary: "Unblock a user (idempotent)", Tags: []string{"users"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{blocked: false}.")},
	})
	addDocumentedPath(document, "/users/{id}/posts", "get", openapi.Operation{
		Summary: "List an author's visible posts", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated posts."), "404": errorResponse("User not found.")},
	})

	// Posts
	addDocumentedPath(document, "/posts", "post", openapi.Operation{
		Summary: "Create a post (media[]: {mediaId} of a READY upload, or {url} hosted https)", Tags: []string{"posts"}, Security: bearer,
		RequestBody: jsonBody("CreatePostRequest"),
		Responses:   map[string]any{"201": jsonResponse("Post with media[] metadata."), "400": errorResponse("Validation."), "403": errorResponse("No university membership.")},
	})
	addDocumentedPath(document, "/posts/{id}", "get", openapi.Operation{
		Summary: "Post detail (visibility-enforced)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Post with likedByMe."), "404": errorResponse("Not found/invisible.")},
	})
	addDocumentedPath(document, "/posts/{id}", "patch", openapi.Operation{
		Summary: "Update post (author only)", Tags: []string{"posts"}, Security: bearer,
		RequestBody: jsonBody("UpdatePostRequest"),
		Responses:   map[string]any{"200": jsonResponse("Updated post."), "403": errorResponse("Not author.")},
	})
	addDocumentedPath(document, "/posts/{id}", "delete", openapi.Operation{
		Summary: "Soft-delete post (author only)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{deleted: true}."), "403": errorResponse("Not author.")},
	})
	addDocumentedPath(document, "/posts/{id}/like", "post", openapi.Operation{
		Summary: "Like a post (idempotent)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{liked: true, likeCount}."), "404": errorResponse("Not found/invisible.")},
	})
	addDocumentedPath(document, "/posts/{id}/like", "delete", openapi.Operation{
		Summary: "Unlike a post (idempotent)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{liked: false, likeCount}.")},
	})
	addDocumentedPath(document, "/posts/{id}/bookmark", "post", openapi.Operation{
		Summary: "Bookmark a post (idempotent)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{bookmarked: true}."), "404": errorResponse("Not found/invisible.")},
	})
	addDocumentedPath(document, "/posts/{id}/bookmark", "delete", openapi.Operation{
		Summary: "Remove a bookmark (idempotent)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{bookmarked: false}.")},
	})
	addDocumentedPath(document, "/posts/{id}/share", "post", openapi.Operation{
		Summary:     "Share a post",
		Description: "Creates a university-scoped share (caption via optional content) referencing the original via sharedPostId; increments the original's shareCount; emits post.created. Shares of shares are rejected; requires ACTIVE membership in the original's university. PostView gains shareCount/sharedPostId/sharedPost (nested original rendered only when viewable).",
		Tags:        []string{"posts"}, Security: bearer,
		RequestBody: map[string]any{
			"content": map[string]any{"type": "string", "maxLength": 5000},
		},
		Responses: map[string]any{
			"201": jsonResponse("The share PostView with sharedPost hydrated."),
			"400": errorResponse("Share of share, or invalid content."),
			"403": errorResponse("No ACTIVE membership in the original's university."),
			"404": errorResponse("Post not found/invisible."),
		},
	})
	addDocumentedPath(document, "/users/me/bookmarks", "get", openapi.Operation{
		Summary: "List the viewer's bookmarked posts (newest bookmark first)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated posts with bookmarkedByMe=true."), "401": errorResponse("Unauthorized.")},
	})
	addDocumentedPath(document, "/hashtags", "get", openapi.Operation{
		Summary: "Search hashtags by prefix (most-used first)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{items: [{name, postCount}]}"), "401": errorResponse("Unauthorized.")},
	})
	addDocumentedPath(document, "/hashtags/{name}/posts", "get", openapi.Operation{
		Summary: "List visible posts with a hashtag", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated posts."), "404": errorResponse("Hashtag not found.")},
	})
	addDocumentedPath(document, "/hashtags/trending", "get", openapi.Operation{
		Summary: "Trending hashtags by recent post activity (default 7-day window)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{items: [{name, postCount, totalCount, lastUsedAt}]}"), "401": errorResponse("Unauthorized.")},
	})
	addDocumentedPath(document, "/feed/trending", "get", openapi.Operation{
		Summary: "Public posts ranked by engagement (likes/comments + recency)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated FeedPage of POST items."), "401": errorResponse("Unauthorized.")},
	})
	addDocumentedPath(document, "/posts/{id}/comments", "post", openapi.Operation{
		Summary: "Comment on a post", Tags: []string{"posts"}, Security: bearer,
		RequestBody: jsonBody("CreateCommentRequest"),
		Responses:   map[string]any{"201": jsonResponse("Comment."), "404": errorResponse("Post not found/invisible.")},
	})
	addDocumentedPath(document, "/posts/{id}/comments", "get", openapi.Operation{
		Summary: "List post comments (oldest first; each with hashtags[])", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("Paginated comments."), "404": errorResponse("Post not found/invisible.")},
	})
	addDocumentedPath(document, "/comments/{id}", "patch", openapi.Operation{
		Summary: "Update comment (author only)", Tags: []string{"posts"}, Security: bearer,
		RequestBody: jsonBody("UpdateCommentRequest"),
		Responses:   map[string]any{"200": jsonResponse("Updated comment."), "404": errorResponse("Not found or not author.")},
	})
	addDocumentedPath(document, "/comments/{id}", "delete", openapi.Operation{
		Summary: "Delete comment (author or post owner)", Tags: []string{"posts"}, Security: bearer,
		Responses: map[string]any{"200": jsonResponse("{deleted: true}."), "403": errorResponse("Forbidden."), "404": errorResponse("Not found.")},
	})
}
