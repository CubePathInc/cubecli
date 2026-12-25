# CubePath Stream with cubecli

`cubecli stream` (alias `cubecli video`) manages CubePath Stream, video on demand: libraries, videos, the player and its analytics. It needs the `video:read` scope for reads and `video:write` for everything else (deleting included). Stream is open to every organization.

## How it fits together

- A **library** holds videos. Creating one also creates, hidden from you, the storage bucket of the organization (the first time) and a CDN zone for the library. They do not appear in `cubecli s3` or `cubecli cdn`.
- **signed** (default): the files can only be played through the player page, which issues short-lived access. **public**: the CDN serves the files as they are, so anyone with a file URL can watch.
- **Allowed domains** make browsers refuse to show the player on other sites. It is a soft lock: it does not stop anyone who is not a browser. For access control use a signed library.
- Every video is encoded to the qualities of the library (240, 360, 480, 720, 1080, 1440 and 2160 by default; never above the original). Changing the qualities or the watermark only affects the next encodings; `stream video reencode` redoes one.
- Storage and delivery are billed at Object Storage and CDN prices. Encoding is free within the monthly quota of the plan; the plan also caps libraries, storage and encodings in flight.

## Upload and encoding states

```
cubecli stream library create "Courses"          # wait for status active
cubecli stream library list
cubecli stream video upload <library> talk.mp4 --title "Opening talk" --wait
cubecli stream video embed <library> <video>
```

A video goes `created` or `fetching`, then `uploading`, `uploaded`, `encoding` (with a percentage) and `ready`; `failed` carries an error code (`unsupported_media`, `download_failed`, `source_too_large`, `source_too_long`, `source_frame_rate_too_high`, `source_too_many_streams`, `source_odd_dimensions`, `incomplete_output`, `timeout`, `canceled`, `encode_failed`, `size_mismatch`, `upload_failed`) and a clear message in your language (`error_message`), which `video show` and `video wait` print next to the code. The limits of a source are a long side up to 8192 pixels, a short side up to 2160, up to 4 hours, up to 64 streams and the pixel rate of 8K at 120 fps; a rejected source does not use encoding minutes. A code that is not in the list is a newer one: read `error_message`. A file is 1 byte to 10 GiB. Ctrl-C during an upload aborts it; if cubecli was killed, `cubecli stream video abort <library> <video>` cleans up (the platform also does after 24 hours).

## Embedding

`stream video embed` prints an iframe pointing at `https://player.cubepath.stream/embed/<library>/<video>`. It is the same for signed and public libraries: the page signs the playback itself. `--component` prints the `<cubepath-player>` web component filled in with the answer of `stream video playback`; it sends no analytics.

`stream video playback <library> <video>` calls `GET /video/libraries/<library>/videos/<video>/playback` and prints the manifest URL and when it expires (`--html` prints the `<script>` and the `<cubepath-player>` element with every value escaped, the `meta` JSON included; `--json` prints the answer as it is; `--expires-in` is 300 to 21600 seconds, 6 hours by default). It works for signed and public libraries. In a signed library the manifest URL carries a playback token that expires, so the printed snippet is for trying the component: on a real site your server makes the same call (an API key with `video:read`) for each visit and writes the answer into the page. The token only gates the first request for each list (manifest, qualities, subtitles, storyboard); chunks already loading keep working for up to about 7 hours whatever `--expires-in` is. A video that is not ready answers 409 and a deleted or removed one 410.

## Subtitles, chapters, poster

- Subtitles: `.vtt` or `.srt`, UTF-8 (or UTF-16 with a BOM), at most 1 MiB and 20 languages per video. They are stored as plain WebVTT (text and bold, italic, underline only).
- Chapters: up to 100, each 1-100 characters, at least a second apart. A text file with one `1:30 Title` per line, or JSON.
- Poster: one of the six stills (`--frame 1-6`) or a JPEG, PNG or WebP of at most 5 MiB.

## Usage and analytics

`stream usage` counts what each library encoded, delivered and stores per UTC month (nothing is charged by it). `stream analytics` reports what the embed page's player saw in the last 7 days by default, up to 30: views, viewers, time watched, startup, rebuffering, errors, countries, embedding sites and devices. They are informative and never used for billing.

## What there is not

No DRM, no live streaming, no customer webhooks and no automatic subtitles.
