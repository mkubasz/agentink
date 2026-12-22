# Defne as the primary secrets provider and AgentInk IAM

**Target:** Default to Defne for Personal. Adopt Defne for Server only after the unattended-service gate below passes. Other providers require explicit configuration. Never switch providers or copy credentials automatically when Defne is unavailable.

**Proposed follow-up to [personal profiles and server storage](personal-profiles-and-server-storage.md).** See the [research note](../research/agentink_sekrety_i_iam.md). This is not a deployment or migration approval.

## 1. Define trust boundaries

Agree on stable profile identities, human and service principals, supported operations and resource scopes. Separate portal credentials from AgentInk identities. Prohibit credential values, including encrypted copies, in AgentInk DuckDB and PostgreSQL. Clarify whether the prohibition extends to vendor internals before selecting a provider. Record the decisions in English specifications, an ADR and an architecture note before code changes.

## 2. Integrate Defne for Personal

Keep the encrypted SQLCipher vault and interactive unlock entirely within Defne. Define a private IPC contract between `agentink-service` and a proposed Defne service backed by `defne-core`. AgentInk stores only the provider ID and opaque, profile-bound vault and record references. Authenticate the calling application and verify the profile, operation and destination before using a record. Return only the sanitized result. Do not expose a generic secret-read API, open `vault.db` from AgentInk or use plaintext CLI exports.

**Personal gate:** use a synthetic record and a local test service. Verify successful authorized use, then denial after lock, revocation, profile change or destination change. Test rotation, missing records and service restart. Unrelated offline features must remain available. Native keyrings and other personal vaults are optional adapters, not prerequisites.

## 3. Qualify Defne for unattended Server use

The current CLI requires a terminal for unlock. Design a dedicated service identity with access only to approved records, independent of any Personal vault. Do not store an unlock password in application settings.

**Server gate:** demonstrate a cold boot without a desktop session or terminal, credential rotation, revocation and cross-profile denial using synthetic credentials. Until this passes, disable secret-dependent Server integrations unless an administrator explicitly configures an approved alternative such as Bitwarden Secrets Manager or Vault.

## 4. Establish authoritative IAM data

Use the OS account for Personal and a trusted OIDC issuer for Server. Key users by issuer and subject. Define a group source, membership freshness limit and revocation behavior. For a single writer, evaluate a versioned private policy file under the durable profile root. Bind principals and groups to roles scoped to projects and integrations. Deny by default and fail closed on invalid policies. Never derive authorization from a disposable index.

**Proof:** distinguish integration use from credential administration. Test group removal, stale sessions, queued work, account recovery and policy restore. Enforce the same decisions across CLI, HTTP, SSE and background operations before enabling shared access.

## 5. Migrate and validate

Inventory credential-bearing configuration without printing values. Require explicit consent, verify the new vault entry before atomically replacing the old value, and handle interruptions without losing the only working copy. Review historical backups and rotate potentially exposed credentials. Do not restore plaintext as a routine rollback.

**Release evidence:** verify synthetic markers are absent from databases, event streams, logs, exports, model prompts, command arguments and browser recordings. Confirm that audit records identify the actor, resource, operation and outcome without revealing secrets. Test in isolated profiles only; no live portal accounts or production vaults.
