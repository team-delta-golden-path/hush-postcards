# Hush

Send a postcard that only one person can read. Your message is locked in your browser before it is sent, and the picture on the front is drawn from the locked message. Change one letter and the whole picture changes.

It is a demo app for the Linkly platform, written in Go. It uses a queue, a DynamoDB table and a bucket, all requested through the new service form.

## Show it to someone

1. **Write something.** Pick a design and type. The picture redraws with every letter, because it is made from the message's fingerprint.
2. **Send it.** The handwriting turns into noise, then the card is paid for, printed and delivered. The four steps show how long each really took.
3. **Open the card.** The noise turns back into words, using the key in the link.
4. **Tamper with it.** One bit out of 8,416 is changed. The browser refuses to open the card, and the picture no longer matches.
5. **Lose the key.** Delete everything from the `#` in the address and open it again. The card is still there, but nobody can read it.
6. **Get declined.** Choose **Empty card** and send. The payment is refused and nothing is printed.
7. **Break it.** Scroll to the sorting office, close the **Print room**, then press **Drop off a sack of 20**. The cards pile up. After 20 seconds the print room opens and the pile clears, with nothing lost.

Closing a counter really stops that service: it stops listening, and the others get "connection refused".

## How the lock works

- The browser makes a new key for each card and locks the message, and who it is to and from, with AES-256-GCM.
- The key goes after the `#` in the link. Browsers never send that part to a server, so the app never sees it.
- Every message is padded to the same size, so its length gives nothing away.
- The fingerprint is the SHA-256 of the locked message. Every mark that differs between two cards of one design comes from it, such as the ticks on the vault's dial or the bricks in the firewall.

The app also serves the page that does the locking, so you are trusting whoever runs it. It is a demo, not a place for real secrets.

## How it works

```mermaid
flowchart LR
  you([Browser]) --> gateway
  gateway --> orders
  gateway --> press
  orders -->|pay| queue[(SQS queue)]
  queue --> courier
  courier -->|1. charge| payments
  courier -->|2. print| press
  courier -->|next step| queue
  courier -->|card moved on| orders
  orders --- table[(DynamoDB)]
  payments --- table
  press --- bucket[(S3 bucket)]
```

| Service | What it does | What it owns |
| --- | --- | --- |
| `gateway` | Serves the page and checks requests. The only one the internet can reach | Nothing |
| `orders` | Takes cards in and records where each one is | Cards, in DynamoDB |
| `payments` | A pretend bank | Charges, in DynamoDB |
| `press` | Draws both sides of the locked card and hands them out | Prints, in S3 |
| `courier` | Takes jobs off the queue and calls the others | Nothing |

The five services run in one container, because the platform's chart runs one container per service and its network rules stop services in different namespaces from calling each other. They still only talk over HTTP and the queue.

| Problem | What happens |
| --- | --- |
| A service is closed | The courier puts the job back on the queue and tries again every 2 seconds. This does not use up the message's 5 tries |
| The queue delivers a message twice | Nothing changes. A card only moves on from the state it should be in, and each order is charged once |
| The app stops halfway | The message comes back after a minute and carries on |
| A step keeps failing | After 5 tries the card is marked lost and SQS moves the message to the dead letter queue |
| Someone presses Send twice | Both requests carry the same key, so there is one card |

There are no image files. Each design is drawn by code in `internal/art`.

## Run it

With Go 1.27, and nothing else. Everything is kept in memory:

```bash
go run .
```

With Docker, against a fake AWS and with the same limits as the platform:

```bash
docker compose up --build
```

Then open http://localhost:8080.

```bash
go test ./...
```

## Put it on the platform

Open a **New service** request in `linkly-golden-path`:

| Field | Value |
| --- | --- |
| Service name | `hush` |
| Team | A team you belong to |
| AWS resources | `queue`, `bucket` and `dynamodb, small`, on separate lines |
| Source repository | `team-delta-golden-path/hush-app` |
| Source commit | The full 40-character ID of the commit on `main` |

It needs no settings or secrets. It reads its namespace and works out the names of its queue, table and bucket. It does not ask for Postgres, which takes much longer to create than the rest.

After that, changes belong in the new `hush` repository.

## Good to know

- Anyone with the whole link can read the card. The sorting office shows every card's picture, but the words stay locked.
- Browsers only allow locking on secure pages, so it needs https or localhost.
- Limits: 20 cards a minute from one address, 120 a minute in total, and one sack of 20 every 15 seconds.
- Anyone who can open the page can close a counter. It always reopens after 20 seconds.
- Logs are JSON, and each line about a card has its number, so you can follow one card through every service.
- If you run more than one pod, closing a counter only closes it in the pod that got the request.

## Endpoints

| Endpoint | What it does |
| --- | --- |
| `GET /healthz` | `200 ok`. Never touches AWS |
| `GET /c/<id>` | Shows a card to the person it was sent to |
| `GET /art/<design>.svg?print=<fingerprint>` | Draws a design from a fingerprint |
| `GET /api/designs` | The designs to pick from |
| `POST /api/cards`, `GET /api/cards/<id>` | Sends a card, and says where it is |
| `GET /api/cards/<id>/front.svg`, `back.svg` | The finished print |
| `GET /api/live` | The sorting office, as a stream of events |
| `POST /api/rush` | Drops off a sack of 20 |
| `POST /api/services/<name>/close` | Closes `payments`, `press` or `courier` for 20 seconds |

The fonts are under the SIL Open Font License. See [web/fonts](web/fonts/README.md).
