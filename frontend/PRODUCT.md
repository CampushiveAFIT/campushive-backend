# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Primary launch audience is **Air Force Institute of Technology (AFIT)** students and campus organizers in Kaduna, designed to expand smoothly to other Nigerian universities. Students use Campus Hive on laptops and phones between lectures, in hostels, and at campus events to stay plugged into department/club communities, discover events, claim free QR tickets, and DM peers.

## Product Purpose

Campus Hive is a campus-first social network, community hub, free event ticketing system, and 1:1 direct messaging platform. Success means a student can sign up, pick their campus, immediately find active communities and upcoming events, RSVP with a scannable QR pass, and message classmates without friction.

## Positioning

Unlike generic social networks or noisy WhatsApp group chats, Campus Hive structures campus life around verified university identity, scoped visibility (Public, University, Community, Followers), first-class free events with QR check-in, and real-time 1:1 messaging backed by a single Go API.

## Operating Context

- **Backend target:** `backend-go` (`http://localhost:3000/api/v1`) + Socket.IO realtime (`notification.created`, `message.created`, `message.updated`, `message.deleted`).
- **Local workflow:** Must run locally with zero `.env` files required, with a toggleable Mock Mode / Live Go API switch so every screen can be previewed without Postgres/Redis.
- **Auth constraints:** Registration creates a `STUDENT` (`UNVERIFIED`) account and sends an email verification token without logging the user in; Login issues a 15-minute in-memory JWT access token + 30-day rotating opaque refresh token with family-reuse revocation. Password requires min 8 chars with at least 1 lowercase, 1 uppercase, and 1 digit.

## Capabilities and Constraints

- 6 implemented backend slices: Identity & Auth, Campus Identity & Communities, Social Graph & Text Posts (with optional Event attachment), Free Events & QR Ticketing, Notifications + Preferences, 1:1 Direct Messaging (idempotent `clientMessageId`).
- No media/file upload endpoints yet (`avatarUrl` is a URL string; posts/comments/messages are text-only).
- No standalone `GET /api/v1/users/:id` public profile endpoint yet.
- Free events only (no payments); events start as `DRAFT` and publish to `PUBLISHED`.

## Brand Commitments

- **Product Name:** Campus Hive
- **Voice:** Energetic & campus-native — punchy, friendly, student-first.
- **Pinned Palette:** `#0BA365` (Deep green), `#5FC935` (Medium vibrant green), `#B6EA36` (Light lime green), `#000000` (Black), `#FFFFFF` (White).
- **Pinned Visual Direction:** Retro incursion aesthetic (inspired by user-supplied retro-OS / neo-brutalist collage references: crisp 2px black structural borders, hard offset block shadows, graph-paper/grid grounds, retro window chrome/titlebars, bold geometric display type, high-contrast sticker/pill energy) — translated strictly into the 5-color Campus Hive palette so it feels cohesive and usable across an entire web app.

## Evidence on Hand

- Live Go backend repository (`campushive-backend/backend-go`) with full OpenAPI & Prisma schema.
- Synthetic AFIT seed data in `src/lib/mockData.ts` for local zero-`.env` previewing (labeled as Mock Mode in the dev toggle).
- No real student testimonials, live user counts, or press quotes exist yet — do not fabricate commercial claims or fake metrics.

## Product Principles

1. **Campus-native energy, zero clutter:** High-personality visual identity that still makes daily student tasks (posting, RSVPing, checking tickets, chatting) fast and scannable.
2. **Instant local previewability:** Every screen works cleanly in Mock Mode with zero `.env` setup and seamlessly switches to the live Go API.
3. **Honest states & clear recovery:** Auth rate limits, password rules, email verification, and token rotation errors explain exactly what happened and what to do next.
4. **One formula, whole app:** Establish the visual grammar on Login/Register and preserve it systematically across feeds, communities, events, tickets, messages, and settings.
