import { execFileSync } from 'node:child_process';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test, type Browser, type Page } from '@playwright/test';

const here = dirname(fileURLToPath(import.meta.url));
const composeFile = join(here, '..', 'docker-compose.e2e.yml');
const mailpit = process.env['E2E_MAILPIT_URL'] ?? 'http://localhost:8025';

const run = Date.now().toString(36);
const password = 'correct-horse-battery';
const owner = { name: 'Olga Owner', email: `olga-${run}@example.test` };
const partner = { name: 'Piotr Partner', email: `piotr-${run}@example.test` };
const petName = `Rex ${run}`;

/** Local date as YYYY-MM-DD, `days` from today. */
function isoDate(days: number): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

async function signUp(page: Page, who: { name: string; email: string }): Promise<void> {
  await page.goto('/register');
  await page.getByLabel('Display name').fill(who.name);
  await page.getByLabel('Email').fill(who.email);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Create account' }).click();
  await expect(page).toHaveURL(/\/pets$/);
}

/** Finds the invite link in the email Mailpit caught for `to`. */
async function inviteLinkFor(to: string): Promise<string> {
  let link = '';
  await expect
    .poll(
      async () => {
        const res = await fetch(`${mailpit}/api/v1/search?query=${encodeURIComponent(`to:${to}`)}`);
        const { messages } = (await res.json()) as { messages: { ID: string }[] };
        if (messages.length === 0) return '';
        const msg = await fetch(`${mailpit}/api/v1/message/${messages[0].ID}`);
        const { Text } = (await msg.json()) as { Text: string };
        link = Text.match(/https?:\/\/\S*\/accept-invite\?token=[^\s"<>]+/)?.[0] ?? '';
        return link;
      },
      { message: 'invite email arrives in Mailpit', timeout: 30_000 },
    )
    .not.toBe('');
  return link;
}

async function newUserPage(browser: Browser): Promise<Page> {
  const context = await browser.newContext();
  return context.newPage();
}

test('sign up, add pet, log visit, upload document, invite partner, see reminder', async ({ browser }) => {
  const page = await newUserPage(browser);

  await test.step('sign up', async () => {
    await signUp(page, owner);
    await expect(page.getByRole('heading', { name: 'Pets' })).toBeVisible();
  });

  await test.step('add a pet', async () => {
    await page.getByRole('link', { name: 'Add pet' }).click();
    await page.getByLabel('Name').fill(petName);
    await page.getByLabel('Species').fill('dog');
    await page.getByRole('button', { name: 'Save' }).click();
    await expect(page.getByRole('heading', { name: petName })).toBeVisible();
  });

  await test.step('log a visit with a follow-up date', async () => {
    await page.getByRole('link', { name: 'Log a visit' }).click();
    await page.getByLabel('Type').selectOption({ label: 'Check-up' });
    await page.getByLabel('Reason').fill('Annual check');
    await page.getByText('More details').click();
    await page.getByLabel('Follow-up date').fill(isoDate(3));
    await page.getByRole('button', { name: 'Save visit' }).click();
    await page.getByRole('link', { name: 'Done' }).click();
    await expect(page.getByRole('heading', { name: petName })).toBeVisible();
  });

  await test.step('upload a document', async () => {
    await page.getByLabel('File').setInputFiles({
      name: 'invoice.pdf',
      mimeType: 'application/pdf',
      buffer: Buffer.from('%PDF-1.4\n% petInVet e2e\n%%EOF\n'),
    });
    await page.getByLabel('Kind').selectOption('invoice');
    await page.getByRole('button', { name: 'Upload' }).click();
    await expect(page.getByText('invoice.pdf')).toBeVisible();
  });

  await test.step('invite a partner who accepts and sees the same pet', async () => {
    const partnerPage = await newUserPage(browser);
    await signUp(partnerPage, partner);

    await page.getByLabel('Invite by email').fill(partner.email);
    await page.getByLabel('Role', { exact: true }).selectOption('editor');
    await page.getByRole('button', { name: 'Send invite' }).click();
    await expect(page.getByRole('status')).toContainText(`Invite sent to ${partner.email}`);

    const link = await inviteLinkFor(partner.email);
    await partnerPage.goto(link);
    await partnerPage.getByRole('button', { name: 'Accept invite' }).click();
    await expect(partnerPage.getByRole('heading', { name: petName })).toBeVisible();
    await expect(partnerPage.getByText('invoice.pdf')).toBeVisible();

    await page.reload();
    await expect(page.getByText(partner.name)).toBeVisible();
    await partnerPage.context().close();
  });

  await test.step('see the follow-up reminder after the worker runs', async () => {
    // The worker runs the reminder job once at start (REMINDER_RUN_ON_START), so restart it now that data exists.
    execFileSync('docker', ['compose', '-f', composeFile, 'restart', 'worker'], { stdio: 'inherit' });

    await page.goto('/reminders');
    await expect(async () => {
      await page.reload();
      await expect(page.getByText('Follow-up visit')).toBeVisible({ timeout: 2_000 });
    }).toPass({ timeout: 60_000 });
    await expect(page.getByText(petName).first()).toBeVisible();
  });
});
