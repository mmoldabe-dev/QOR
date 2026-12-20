# QOR

QOR is an app for groups that pool money toward a shared goal and want to decide together how to spend it. Each fund has its own wallet on the Zcash testnet. Members see the shared balance, their own contributions, proposals and the transfer history. A payment needs the approval and signatures of several members. For example, if a fund is set to "2 of 3", two of the three signers sign each transfer.

## Who it is for

| Who | What they can do in QOR |
| --- | --- |
| Friends and travel companions | Pool a trip budget, agree on a booking or tickets, and return the leftovers after the trip. |
| Families and close people | Keep a shared budget for purchases and events, set money aside in pots, and see who contributed how much. |
| Teams and communities | Collect contributions for a project or an event, approve expenses, and keep a history of decisions for members. |

## How a shared fund works

1. **Creation.** The owner sets the fund name and the number of signatures required for a transfer, then invites members by link.
2. **Contributions.** Each member has a personal deposit address for the fund. Once the network confirms a transfer, it appears in the shared balance and in that member's contribution history.
3. **Proposal.** A member states the purpose, recipient, amount and fee limit. When an exchange rate is available, the amount can be entered in tenge, and QOR shows the ZEC equivalent. The amount and the fee limit are reserved until a decision is made.
4. **Voting and signing.** Signers see the proposal terms and vote. Once the threshold is reached, they sign the transfer on their own devices. The proposal shows its status and the transaction ID.
5. **Closing.** When the goal is reached, the owner starts closing the fund. QOR calculates the payout from the available balance in proportion to positive net contributions. Signers approve and sign the payout, and the funds are sent to the Zcash addresses the members have specified.

**Example.** Three friends create a fund for a trip to Burabay, and each puts in their share. Aliya proposes paying for a cabin for 30,000 ₸. Bek and Vera approve the proposal and sign the transfer. After the trip, the friends close the fund, and QOR calculates how much of the remainder to return to each of them.

For day-to-day use a fund also has **pots** for separate goals, **loans and reimbursements**, and **expense splitting** with debt settlement between members. In the **chat** members can discuss decisions, the **calendar** tracks deadlines, and **analytics** shows income, expenses and fees.

## How signing works

Members' browsers jointly generate the fund key and store their own encrypted shares. The Go API coordinates proposals and voting and keeps the books. The Rust Zcash service builds the transaction, and the browser signer checks recipients, amounts and fee against the approved proposal. When the service has collected the required number of partial signatures, it combines them and broadcasts the transaction to the network. [More on keys and signing](docs/keys-and-signing.md).

## Running the demo

You need Docker with Compose and OpenSSL. Create a `.env` file in the repository root and keep it for later runs.

```sh
cp .env.example .env
```

Fill in `QOR_POSTGRES_PASSWORD` and `QOR_SECRET_KEY` with two separate values from `openssl rand -hex 32`. If you change the external address, set `QOR_APP_ORIGIN` to the exact origin of the browser and set the port in `QOR_HTTP_PORT`.

| Command | What starts |
| --- | --- |
| `make up` | Postgres, the Go API, zcash-svc and a production build with the in-browser WASM signer. Data is kept in Docker volumes. |
| `make demo` | A separate local stand with a simulated network for a quick rehearsal. |
| `make down` | Stops both stacks and keeps the data. |

Open [http://localhost:8080](http://localhost:8080). Only one of the two stacks can run on the port at a time. The first testnet start waits for zcash-svc to become ready and depends on access to lightwalletd. The testnet uses test coins (TAZ). [How keys and network tests work](docs/keys-and-signing.md).

## Walkthrough for the jury

To check it with two people, register **two separate accounts** and open them in different browser profiles. The first account creates a fund with a threshold of two signatures, and the second joins by invitation. The "2 of 3" scenario needs a third account.

1. On the home page, open **"View the demo fund"** to show the balance, voting and history right away.
2. For the live scenario, create a fund and accept the invitation from the second account. For "2 of 3", invite one more member.
3. Complete both rounds of key creation. On the testnet the members compare the same security code, save their shares and download backups.
4. Top up the fund to a member's address and wait for confirmations. Create a spend proposal with a wallet address, an amount and a fee limit. Two members approve and sign the transfer. The status and transaction ID are visible in the proposal.
5. On the **"Closing"** screen, set the Zcash payout addresses. QOR distributes the available balance by positive net contributions. After the transfers are approved, signed and confirmed, the result is available from the profile.

For a time-limited demo, prepare a confirmed test deposit in advance. If the network is unavailable, open the ready-made demo fund or run the Playwright scenario against a local API. It simulates the deposit, confirms the spend and checks the payout on closing.

## Recovering a key share

While the share is still accessible, open **Profile → Signing keys → Create recovery kit**. Store the downloaded file and the code separately. If you forget the share password, sign in to the same account and restore the share from the file and the code with a new password. The kit is created in the browser. Without a recovery kit made in advance, a regular backup still requires the old share password.

## Checks

```sh
cd web && npm ci && cd ..
make check
```

Browser checks and the Playwright setup are described in [web/README.md](web/README.md). The basic testnet scenario of the browser test creates a wallet through the real WASM and zcash-svc. Network payments and the IDs of verified transactions are described separately in the [signing document](docs/keys-and-signing.md).
