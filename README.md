# GlassGate

GlassGate is a proof-of-concept server-side browser gateway for JS-heavy websites.
It launches a fresh Chromium profile per session, renders the target website on the server, streams browser frames to a thin HTML client over WebSocket, and forwards user input back through Rod/CDP.
The local browser acts only as a terminal. Target-site JavaScript, cookies, storage, tracking, and downloads remain inside the server-controlled browser session.

