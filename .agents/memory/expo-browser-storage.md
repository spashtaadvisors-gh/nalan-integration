---
name: Expo browser credential storage
description: Native SecureStore cannot be assumed to have a working browser polyfill.
---

Verify native storage support on the installed SDK instead of assuming Expo browser previews polyfill SecureStore.

**Why:** The installed Expo SecureStore web module was empty despite general guidance describing browser support, which would fail login before the OTP request.

**How to apply:** Keep native credentials OS-backed; use explicit tab-scoped browser storage for preview sessions and disclose that closing a tab can require OTP again. Never treat browser storage as encrypted native storage.
