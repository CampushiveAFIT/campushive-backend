# Campus Hive — Frontend

React + TypeScript + Vite web application (and installable mobile PWA) for **Campus Hive**, targeting the `backend-go` API.

---

## 1. Quick Start (No `.env` Required)

You can run and test **every screen locally** without Postgres, Redis, or any `.env` file using the built-in **Mock Mode**:

```bash
npm install
npm run dev
```

Open **http://localhost:5173** in your browser.

### Instant Demo Walkthrough
1. **Sign In (`/login`):** Click **Fill demo AFIT student account** → **Sign in to Campus Hive** (or switch to **Create account** to test the live password rules & email verification flow).
2. **Campus Onboarding (`/onboarding/university`):** Select **Air Force Institute of Technology (AFIT)** (or search other campuses) → **Enter Campus Hive**.
3. **Feeds & New Post (`/`):**
   - Switch between **For You** and **My Campus**.
   - Click the green **New post** button on the dock (desktop) or top bar (mobile) to open the full-focus composer, then click **Publish post**.
   - Click any post card to open the full post & comments (`/posts/:id`).
4. **Communities (`/communities`):** Filter by type, click the green **`+`** dock button or dashed card to create a community, open a community to test **Join / Leave**, **Posts**, **Events**, **Members**, and **Manage** (owner role promotion/demotion, member removal, deactivate).
5. **Events & Free QR Tickets (`/events`, `/tickets`):**
   - Browse upcoming events, host a new draft event, publish it, and claim a free QR ticket.
   - Open **My tickets** to view your scannable QR pass (`/tickets/:id`).
   - On an event you host, open **Ticket check-in** (`/events/:id/check-in`) and click **Fill demo ticket code** → **Verify & check in**.
6. **1:1 Direct Messages (`/messages`):** Filter **All / Unread**, start a new chat via the green icon, or tap any conversation for the full-screen chat view (send, edit, and delete messages).
7. **Notifications (`/notifications`):** Tap the bell icon in the top header to filter **All / Unread**, tap alerts to deep-link, or **Mark all read**.
8. **Profile & Settings (`/profile`):** View posts, followers, following, and open the **Settings** tab to edit your profile, switch campus, toggle Mock/Live backend mode, enable device notifications, change password, or sign out.
9. **Global Search (`/search`):** Type `AFIT`, `Hackathon`, or `Robotics` in the top search bar to search across People, Communities, Events, Posts, and Campuses.

---

## 2. Connecting to the Live Go Backend (`backend-go`)

1. Start `backend-go` locally on port `3000` (`http://localhost:3000/api/v1`, with default `CORS_ORIGIN=http://localhost:5173`).
2. In the frontend, flip the **Mock / Live** pill (available on the Login footer, top header on desktop, or **Profile → Settings → Backend mode**) to **Live**.
3. Optional overrides (only needed if your API is not on `localhost:3000`):
   - `VITE_API_URL=https://your-api.example.com/api/v1`
   - `VITE_WS_URL=https://your-api.example.com`
   - `VITE_DATA_SOURCE=live`

---

## 3. Testing as a Mobile PWA (Add to Home Screen + Push)

1. Run Vite exposed to your local network:
   ```bash
   npm run dev -- --host
   ```
2. Open the printed LAN URL on your phone (or deploy over HTTPS for full iOS/Android Push support).
3. **iOS Safari:** Tap **Share → Add to Home Screen**, then launch Campus Hive from your home screen.
4. **Android Chrome:** Tap **Menu → Install app / Add to Home screen**.
5. **Enable Device Alerts:** Go to **Profile → Settings → Notifications → Enable alerts**.
   - Foreground Socket.IO notifications fire automatically when connected.
   - For closed-app background push, generate VAPID keys (`npx web-push generate-vapid-keys`), set `VAPID_PUBLIC_KEY` and `VAPID_PRIVATE_KEY` in `backend-go/.env`, and run the latest Go migrations.

---

## 4. Scripts

| Command | Purpose |
|---|---|
| `npm run dev` | Start Vite dev server on `http://localhost:5173` |
| `npm run build` | Type-check (`tsc -b`) and create production build in `dist/` |
| `npm run typecheck` | Run TypeScript type check only |
| `npm run preview` | Preview the production build locally |
