import {clippie} from 'clippie';
import {debounce, throttle} from 'throttle-debounce';
import {showTemporaryTooltip} from '../modules/tippy.js';
import {PUT} from '../modules/fetch.ts';
import {showErrorToast} from '../modules/toast.ts';

const {copy_success, copy_error} = window.config.i18n;

function escapedGitOption(name:string, value:string) {
  if (value.includes('\n')) {
    // .toBase64 is widely available since 2025 according to MDN
    // works for emoji (unlike btoa)
    const encoded = new TextEncoder().encode(value).toBase64();
    return `${name}='{base64}${encoded}'`;
  }
  // this is meant for the shell: enclose in single quotes after escaping them
  return `${name}='${value.replaceAll("'", "'\\''")}'`;
}

export function initRepoPullAgit() {
  const formElt = document.getElementById('new-pull-agit') as HTMLFormElement;
  if (!formElt) return;

  const gitCommand = document.getElementById(
    'git-command-line',
  ) as HTMLInputElement;

  const templateFile = new FormData(formElt).get('template-file');

  const updateGitCommand = async (target: HTMLFormElement) => {
    const data = new FormData(target);
    const getString = (name: string): string => {
      const v = data.get(name);
      if (typeof v !== 'string') {
        throw new Error(`${name} should be a string, got a ${typeof v}`);
      }
      return v;
    };
    const title = getString('title').trim();

    const description = templateFile ?
      await renderYamlTemplate(data) :
      getString('content').trim();
    const head = getString('local') || 'HEAD';
    const base = getString('base');
    const topic =
      getString('local') ||
      title
        .toLowerCase()
        .replace(/ /g, '-')
        .replace(/[^\w-]+/g, '')
        .slice(0, 32);

    const s = `git push origin ${head}:refs/for/${base}/${topic} -o ${escapedGitOption('title', title)} -o ${escapedGitOption('description', description)}`;
    gitCommand.value = s;
    return s;
  };

  const renderFormHideError = () => {
    updateGitCommand(formElt).catch(() => {});
  };
  // templateFile requires a server round-trip: only render when nothing has been typed for 1s
  const throttledUpdate = templateFile ?
    debounce(1000, renderFormHideError) :
    throttle(100, renderFormHideError);
  formElt.addEventListener('input', throttledUpdate); // for user typing
  formElt.addEventListener('change', throttledUpdate); // for the branch selector
  formElt.addEventListener('submit', async (e) => {
    e.preventDefault();
    try {
      const text = await updateGitCommand(e.target as HTMLFormElement);
      const success = await clippie(text);
      showTemporaryTooltip(gitCommand, success ? copy_success : copy_error);
    } catch (err) {
      showErrorToast(err.message);
    }
  });
  renderFormHideError();
}

async function renderYamlTemplate(form: FormData) {
  // only keep relevant fields
  const data = new FormData();
  for (const [key, value] of form.entries()) {
    if (key === 'template-file' || key.startsWith('form-field-')) {
      data.set(key, value);
    }
  }
  const resp = await PUT('', {
    data,
  });
  const text = await resp.text();
  if (resp.status !== 200) {
    throw new Error(`Error ${resp.status}: ${text.trim()}`);
  }
  return text;
}
