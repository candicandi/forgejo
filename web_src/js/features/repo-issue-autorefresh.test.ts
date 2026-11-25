import {expect, test, vi} from 'vitest';

import {isRefreshBlocked} from './repo-issue-autorefresh.ts';

vi.mock('./repo-issue.js', () => ({}));
vi.mock('./repo-issue-content.js', () => ({}));
vi.mock('./comp/ReactionSelector.js', () => ({}));

function render(html: string): Document {
  document.body.innerHTML = html;
  return document;
}

const page = `
  <div id="issue-title-region">
    <div id="issue-title-editor" class="tw-hidden"><input></div>
  </div>
  <div id="issue-timeline">
    <div class="timeline-item comment"><div class="edit-content-zone tw-hidden"></div></div>
    <div class="comment-code-cloud"><form class="comment-form tw-hidden"><textarea></textarea></form></div>
    <div id="issue-comment-form-item"><form id="comment-form"><textarea></textarea></form></div>
  </div>
  <div id="issue-sidebar">
    <div class="ui dropdown select-label"><input class="search"></div>
  </div>
`;

test('isRefreshBlocked: idle page', () => {
  expect(isRefreshBlocked(render(page))).toEqual('');
});

test('isRefreshBlocked: typing in the comment form does not block', () => {
  const doc = render(page);
  doc.querySelector<HTMLTextAreaElement>('#comment-form textarea').focus();
  expect(isRefreshBlocked(doc)).toEqual('');
});

test('isRefreshBlocked: open dropdown', () => {
  const doc = render(page);
  doc.querySelector('.select-label').classList.add('active');
  expect(isRefreshBlocked(doc)).toEqual('menu');
});

test('isRefreshBlocked: editing a comment', () => {
  const doc = render(page);
  doc.querySelector('.edit-content-zone').classList.remove('tw-hidden');
  expect(isRefreshBlocked(doc)).toEqual('editing');
});

test('isRefreshBlocked: editing the title', () => {
  const doc = render(page);
  doc.querySelector('#issue-title-editor').classList.remove('tw-hidden');
  expect(isRefreshBlocked(doc)).toEqual('editing');
});

test('isRefreshBlocked: replying to a code comment', () => {
  const doc = render(page);
  doc.querySelector('.comment-code-cloud .comment-form').classList.remove('tw-hidden');
  expect(isRefreshBlocked(doc)).toEqual('editing');
});

test('isRefreshBlocked: focused input in a region', () => {
  const doc = render(page);
  doc.querySelector<HTMLInputElement>('.select-label input').focus();
  expect(isRefreshBlocked(doc)).toEqual('editing');
});

test('isRefreshBlocked: merge form open', () => {
  const doc = render(`${page}<div id="pull-request-merge-form"><form></form></div>`);
  expect(isRefreshBlocked(doc)).toEqual('merging');
});
