// The Spend page's Connect dialogs: what each optional agent-quotas key
// unlocks, where to create it, and the fields to paste. The daemon checks a
// pasted key with one read-only call and keeps it in the Keychain
// (agent-quotas: POST /v1/credentials/{name}); this file holds no secret.
// The OpenAI balance goes the same way but is no secret: a typed amount
// (plain), kept beside agent-quotas' state.

/** The narrowest RAM policy for the Alibaba AccessKey: read Token Plan seats. */
export const ALIBABA_POLICY = JSON.stringify(
  {
    Version: '1',
    Statement: [{ Effect: 'Allow', Action: ['modelstudio:GetSubscriptionSeatDetails'], Resource: '*' }],
  },
  null,
  2,
);

/**
 * @typedef {{key: string, label: string, placeholder: string, plain?: boolean}} Field
 * @typedef {{name: string, cmd: string, short: string, title: string, unlocks: string,
 *   removes: string, access: string, url: string, open: string, steps: string[], fields: Field[],
 *   setting?: boolean, policy?: string, links?: {label: string, url: string}[]}} Connector
 */

/** @type {Record<string, Connector>} */
export const CONNECTORS = {
  'openrouter-management': {
    name: 'openrouter-management',
    cmd: 'connect-openrouter',
    short: 'OpenRouter management key',
    title: 'Connect an OpenRouter management key',
    unlocks:
      "OpenRouter's spend history then covers the whole account (every app and key), not only the calls OpenCode made on this machine.",
    removes: "OpenRouter's spend history goes back to the calls OpenCode made on this machine.",
    access:
      "agent-quotas only reads the account's activity with it (GET /api/v1/activity). If the page offers a read-only or narrower choice, pick it.",
    url: 'https://openrouter.ai/settings/management-keys',
    open: 'Open OpenRouter’s management keys',
    steps: [
      'Open the management keys page and sign in.',
      'Create a key; name it agent-quotas, so you know what uses it.',
      'Copy the key (OpenRouter shows it once) and paste it below.',
    ],
    fields: [{ key: 'key', label: 'Management key', placeholder: 'sk-or-v1-…' }],
  },
  'alibaba-accesskey': {
    name: 'alibaba-accesskey',
    cmd: 'connect-alibaba',
    short: 'Alibaba AccessKey',
    title: 'Connect an Alibaba Cloud AccessKey',
    unlocks:
      "For a Token Plan Team Edition: its seats then show their exact Credits (used, total and the renewal) from Model Studio's seat API. A Personal Edition plan has no such API: Alibaba shows its usage only in the console, so this key reads nothing for it (sign in the Alibaba CLI instead: npm i -g bailian-cli, then bl auth login --oauth --console-site international).",
    removes: "The Token Plan goes back to the Alibaba CLI's percentages, when it is signed in.",
    access:
      'Give it to a RAM user of its own that may only read Token Plan seats (the policy below), never your main account’s key.',
    url: 'https://ram.console.alibabacloud.com/users/create',
    open: 'Open the RAM console: Create User',
    steps: [
      'Create User (international RAM console): logon name agent-quotas-reader; for access, tick only “Using permanent AccessKey to access” (OpenAPI), not console logon. Create it.',
      'Copy the AccessKey ID and the AccessKey secret now: the secret is shown only once.',
      'Policies → Create Policy → JSON: paste the policy below; name it AgentQuotasTokenPlanSeatRead.',
      'Users → agent-quotas-reader → Permissions → Grant Permission: that policy, for the whole account.',
      'Paste both halves below and press Check and save.',
    ],
    links: [{ label: 'Policies', url: 'https://ram.console.alibabacloud.com/policies' }],
    policy: ALIBABA_POLICY,
    fields: [
      { key: 'id', label: 'AccessKey ID', placeholder: 'LTAI…' },
      { key: 'secret', label: 'AccessKey secret', placeholder: 'secret' },
    ],
  },
  'openai-admin': {
    name: 'openai-admin',
    cmd: 'connect-openai',
    short: 'OpenAI admin key',
    title: 'Connect an OpenAI admin key',
    unlocks:
      'The API credit left, and what the API cost today, this week and this month. OpenAI has no documented way for a key to read the balance: if yours cannot, you enter the balance once and agent-quotas takes off what OpenAI bills from then on.',
    removes: 'The OpenAI credit and spend are no longer shown.',
    access:
      'An admin key can manage your whole OpenAI organization, so narrow it: where the page offers permissions, allow only reading usage (or read only). An ordinary API key cannot read the costs. agent-quotas only ever reads with it.',
    url: 'https://platform.openai.com/settings/organization/admin-keys',
    open: 'Open OpenAI’s admin keys',
    steps: [
      'Open the admin keys page and sign in; only an owner of the organization sees it.',
      'Create an admin key; name it agent-quotas, so you know what uses it.',
      'Copy the key (OpenAI shows it once) and paste it below.',
    ],
    fields: [{ key: 'key', label: 'Admin key', placeholder: 'sk-admin-…' }],
  },
  'openai-balance': {
    name: 'openai-balance',
    cmd: 'openai-balance',
    short: 'OpenAI balance',
    title: 'Enter the OpenAI balance',
    setting: true,
    unlocks:
      'agent-quotas counts down from this amount as OpenAI bills your calls. It cannot see a top-up or credit that expires, so enter the new balance after either.',
    removes: 'The credit left is no longer shown.',
    access: '',
    url: 'https://platform.openai.com/settings/organization/billing/overview',
    open: 'Open OpenAI’s billing page',
    steps: ['Read the credit balance on the billing page.', 'Type it below, in dollars.'],
    fields: [{ key: 'balance', label: 'Balance now, in dollars', placeholder: '42.50', plain: true }],
  },
};

/** The connector a command opens, by its command name. */
export const byCmd = (cmd) => Object.values(CONNECTORS).find((c) => c.cmd === cmd) ?? null;

/** A pasted value has a key's shape: what agent-quotas accepts. */
export const keyShaped = (v) => /^[A-Za-z0-9._~+/=-]{8,512}$/.test(v.trim());

/** A typed value is a dollar amount: "42.5", "$42.50", "1,250.00". */
export const amountShaped = (v) => /^\$?\s*(\d+|\d{1,3}(,\d{3})+)(\.\d*)?$/.test(v.trim());

/** @param {Field} f @param {string} v */
export const fieldReady = (f, v) => (f.plain ? amountShaped(v) : keyShaped(v));
