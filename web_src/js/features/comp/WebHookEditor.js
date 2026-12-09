import {POST} from '../../modules/fetch.ts';
import {toggleElem} from '../../utils/dom.ts';

export function initCompWebHookEditor() {
  if (!document.querySelectorAll('.new.webhook').length) {
    return;
  }

  // some webhooks (like Gitea) allow to set the request method (GET/POST), and it would toggle the "Content Type" field
  const httpMethodInput = document.getElementById('http_method');
  if (httpMethodInput) {
    const updateContentType = function () {
      const visible = httpMethodInput.value === 'POST';
      toggleElem(document.getElementById('content_type').closest('.field'), visible);
    };
    updateContentType();
    httpMethodInput.addEventListener('change', updateContentType);
  }

  // the Apprise webhook notifies a list of URLs, which are added and removed one row at a time
  const appriseUrls = document.getElementById('apprise-urls');
  if (appriseUrls) {
    const addButton = document.getElementById('apprise-add-url');
    const updateAppriseUrls = function () {
      const rows = appriseUrls.querySelectorAll('.apprise-url');
      // there is always one row left to type a URL into
      for (const row of rows) {
        row.querySelector('.apprise-remove-url').disabled = rows.length < 2;
      }
      // a new row can only be added once the last one is filled in
      addButton.disabled = !rows[rows.length - 1].querySelector('input').value.trim();
    };
    appriseUrls.addEventListener('click', (e) => {
      const removeButton = e.target.closest('.apprise-remove-url');
      if (!removeButton) return;
      removeButton.closest('.apprise-url').remove();
      updateAppriseUrls();
    });
    appriseUrls.addEventListener('input', updateAppriseUrls);
    addButton.addEventListener('click', () => {
      const row = appriseUrls.querySelector('.apprise-url').cloneNode(true);
      const input = row.querySelector('input');
      input.value = '';
      appriseUrls.append(row);
      updateAppriseUrls();
      input.focus();
    });
    updateAppriseUrls();
  }

  // Test delivery
  document.getElementById('test-delivery')?.addEventListener('click', async function () {
    this.classList.add('is-loading', 'disabled');
    await POST(this.getAttribute('data-link'));
    setTimeout(() => {
      window.location.href = this.getAttribute('data-redirect');
    }, 5000);
  });
}
