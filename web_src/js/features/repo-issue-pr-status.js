export function initRepoPullRequestCommitStatus() {
  // delegated, so that it also works for content that is dynamically updated (see repo-issue-autorefresh.ts)
  document.addEventListener('click', (e) => {
    const btn = e.target.closest('.commit-status-hide-checks');
    if (!btn) return;
    const list = btn.closest('.commit-status-panel').querySelector('.commit-status-list');
    list.style.maxHeight = list.style.maxHeight ? '' : '0px'; // toggle
    btn.textContent = btn.getAttribute(list.style.maxHeight ? 'data-show-all' : 'data-hide-all');
  });
}
