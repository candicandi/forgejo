// @watch start
// templates/repo/issue/view_content/**
// templates/repo/issue/view_title.tmpl
// templates/repo/issue/view_content.tmpl
// web_src/js/features/repo-issue-autorefresh.ts
// web_src/js/modules/user-events.ts
// services/issueevents/**
// @watch end

import {expect, type APIRequestContext} from '@playwright/test';
import {test} from './utils_e2e.ts';

test.use({user: 'user2'});

// changes are made by user1, while user2 looks at the issue
const headers = {
  'Content-Type': 'application/json',
  'Authorization': `Basic ${btoa('user1:password')}`,
};

async function createIssue(request: APIRequestContext, title: string): Promise<number> {
  const resp = await request.post('/api/v1/repos/user2/repo1/issues', {headers, data: {title, body: 'Issue body'}});
  expect(resp.ok()).toBeTruthy();
  return (await resp.json()).number;
}

async function addComment(request: APIRequestContext, index: number, body: string) {
  const resp = await request.post(`/api/v1/repos/user2/repo1/issues/${index}/comments`, {headers, data: {body}});
  expect(resp.ok()).toBeTruthy();
}

test('Issue page updates itself', async ({page, request}) => {
  const index = await createIssue(request, 'Autorefresh: updates');
  await page.goto(`/user2/repo1/issues/${index}`);
  await expect(page.locator('#issue-timeline')).toBeVisible();

  // a draft comment must survive the updates
  await page.locator('#comment-form textarea').fill('An unfinished draft');

  await addComment(request, index, 'A comment by user1');
  let resp = await request.post(`/api/v1/repos/user2/repo1/issues/${index}/labels`, {headers, data: {labels: [1]}});
  expect(resp.ok()).toBeTruthy();
  resp = await request.patch(`/api/v1/repos/user2/repo1/issues/${index}`, {headers, data: {state: 'closed'}});
  expect(resp.ok()).toBeTruthy();

  await expect(page.locator('#issue-timeline .render-content', {hasText: 'A comment by user1'})).toBeVisible();
  await expect(page.locator('#issue-sidebar .labels.list .item', {hasText: 'label1'})).toBeVisible();
  await expect(page.locator('#issue-title-region .issue-state-label')).toContainText('Closed');
  await expect(page.locator('#status-button')).toContainText('Reopen');
  await expect(page.locator('#comment-form textarea')).toHaveValue('An unfinished draft');
});

test('Issue page does not update while a menu is open', async ({page, request}) => {
  const index = await createIssue(request, 'Autorefresh: menu');
  await page.goto(`/user2/repo1/issues/${index}`);
  await expect(page.locator('#issue-timeline')).toBeVisible();

  const labelSelector = page.locator('#issue-sidebar .select-label');
  await labelSelector.click();
  await expect(labelSelector).toHaveClass(/active/);

  await addComment(request, index, 'A comment while the menu is open');
  // trigger the check immediately instead of waiting for the event
  await page.evaluate(() => document.dispatchEvent(new Event('simulate-polling-interval')));
  // eslint-disable-next-line playwright/no-wait-for-timeout
  await page.waitForTimeout(2000);
  await expect(page.locator('#issue-timeline .render-content', {hasText: 'A comment while the menu is open'})).toHaveCount(0);
  await expect(labelSelector).toHaveClass(/active/);

  // close the menu, the update is applied then
  await page.locator('h1').click();
  await expect(page.locator('#issue-timeline .render-content', {hasText: 'A comment while the menu is open'})).toBeVisible();
});

test('New comments are interactive', async ({page, request}) => {
  const index = await createIssue(request, 'Autorefresh: interactive');
  await page.goto(`/user2/repo1/issues/${index}`);
  await expect(page.locator('#issue-timeline')).toBeVisible();

  await addComment(request, index, 'React to me');
  const comment = page.locator('#issue-timeline .timeline-item.comment', {hasText: 'React to me'});
  await expect(comment).toBeVisible();

  await comment.locator('.select-reaction').click();
  await comment.locator('.select-reaction .item.reaction[data-reaction-content="+1"]').click();
  await expect(comment.locator('.comment-reaction-button[data-reaction-content="+1"]')).toBeVisible();
});
