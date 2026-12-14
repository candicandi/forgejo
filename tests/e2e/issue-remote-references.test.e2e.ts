// @watch start
// templates/repo/issue/view_content/sidebar/**
// templates/repo/issue/remote_reference_state.tmpl
// web_src/css/repo/issue-**
// @watch end

import {expect} from '@playwright/test';
import {test} from './utils_e2e.ts';
import {screenshot} from './shared/screenshots.ts';
import {accessibilityCheck} from './shared/accessibility.ts';

test.use({user: 'user2'});

for (const colorScheme of ['light', 'dark'] as const) {
  test(`Remote reference sidebar in ${colorScheme} theme`, async ({page}) => {
    await page.emulateMedia({colorScheme});
    await page.goto('/user2/repo256/issues/10001');
    const sidebar = page.locator('.remote-issue-references');
    await expect(sidebar.getByText('Blocked by (external)', {exact: true}).first()).toBeVisible();
    await expect(sidebar.locator('.remote-issue-reference')).toHaveCount(3);
    await expect(sidebar.getByText('Open', {exact: true})).toBeVisible();
    await expect(sidebar.getByText('Closed', {exact: true})).toBeVisible();
    await expect(sidebar.getByText('Merged', {exact: true})).toBeVisible();
    await expect(sidebar.getByLabel('External issue or pull request URL')).toBeVisible();
    await expect(sidebar.getByRole('button', {name: 'Remove external reference'})).toHaveCount(3);
    if (process.env.VISUAL_TEST) {
      await sidebar.screenshot({path: test.info().outputPath(`sidebar-${colorScheme}.png`)});
    }
    await screenshot(page, sidebar, 8);
    await sidebar.getByLabel('Link type').selectOption('blocking');
    await expect(sidebar.getByLabel('Link type')).toHaveValue('blocking');
    await accessibilityCheck({page}, ['.remote-issue-references'], [], []);
  });
}
