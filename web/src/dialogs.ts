export interface Field {
  name: string;
  label: string;
  type?: 'text' | 'textarea' | 'select' | 'file';
  value?: string;
  options?: { value: string; label: string }[];
  placeholder?: string;
}

/**
 * Shows a modal form and resolves with the field values, or undefined if
 * cancelled. File fields resolve with the file's text.
 */
export function formDialog(title: string, fields: Field[], submitLabel = 'OK'): Promise<Record<string, string> | undefined> {
  return new Promise((resolve) => {
    const dialog = document.createElement('dialog');
    dialog.className = 'settings';
    const form = document.createElement('form');
    const h2 = document.createElement('h2');
    h2.textContent = title;
    form.append(h2);
    const inputs = new Map<string, HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>();
    for (const f of fields) {
      const label = document.createElement('label');
      label.className = 'field';
      const span = document.createElement('span');
      span.textContent = f.label;
      let input: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
      if (f.type === 'textarea') {
        input = document.createElement('textarea');
        input.rows = 8;
      } else if (f.type === 'select') {
        input = document.createElement('select');
        for (const o of f.options ?? []) {
          const opt = document.createElement('option');
          opt.value = o.value;
          opt.textContent = o.label;
          input.append(opt);
        }
      } else {
        input = document.createElement('input');
        input.type = f.type ?? 'text';
      }
      if (f.value !== undefined && f.type !== 'file') input.value = f.value;
      if (f.placeholder && 'placeholder' in input) input.placeholder = f.placeholder;
      label.append(span, input);
      form.append(label);
      inputs.set(f.name, input);
    }
    const buttons = document.createElement('div');
    buttons.className = 'buttons';
    const cancel = document.createElement('button');
    cancel.type = 'button';
    cancel.textContent = 'Cancel';
    const ok = document.createElement('button');
    ok.type = 'submit';
    ok.textContent = submitLabel;
    buttons.append(cancel, ok);
    form.append(buttons);
    dialog.append(form);
    document.body.append(dialog);

    let result: Record<string, string> | undefined;
    cancel.addEventListener('click', () => dialog.close());
    form.addEventListener('submit', (e) => {
      e.preventDefault();
      void (async () => {
        const out: Record<string, string> = {};
        for (const [name, input] of inputs) {
          if (input instanceof HTMLInputElement && input.type === 'file') {
            out[name] = (await input.files?.[0]?.text()) ?? '';
          } else {
            out[name] = input.value;
          }
        }
        result = out;
        dialog.close();
      })();
    });
    dialog.addEventListener('close', () => {
      dialog.remove();
      resolve(result);
    });
    dialog.showModal();
    (inputs.values().next().value as HTMLElement | undefined)?.focus();
  });
}
