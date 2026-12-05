---
name: outbox-deliver
description: Package and deliver files, reports, or archives to the mobile PWA Outbox directory (${AGY_OUTBOX_DIR}).
---

# Outbox Delivery Workflow

1. Determine the Outbox directory from `${AGY_OUTBOX_DIR}` (fallback `~/agy-outbox`).
2. Create the directory if needed and copy/write the final deliverable inside it with a clean, descriptive filename.
3. Verify the file exists and is non-empty, then state the exact filename in your reply so the PWA renders the download/preview card.
