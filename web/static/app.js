// Tells the server the browser's time zone, so "today" is right.
document.cookie = 'tz=' + Intl.DateTimeFormat().resolvedOptions().timeZone + '; path=/; max-age=31536000; SameSite=Lax';

// Choosing a sort order applies it right away.
document.addEventListener('change', (event) => {
  if (event.target.matches('select[data-autosubmit]')) event.target.form.requestSubmit();
});

// Open menus close on an outside click or Escape.
const closeMenus = (keep) => {
  for (const menu of document.querySelectorAll('details.dropdown[open]')) {
    if (!menu.contains(keep)) menu.open = false;
  }
};
document.addEventListener('click', (event) => closeMenus(event.target));
document.addEventListener('keydown', (event) => { if (event.key === 'Escape') closeMenus(null); });

// Ask before anything that removes data.
document.addEventListener('submit', (event) => {
  const question = event.submitter?.dataset.confirm;
  if (question && !confirm(question)) event.preventDefault();
});

// Buttons show that something is happening while the page loads.
document.addEventListener('submit', (event) => {
  const button = event.submitter;
  if (!button || event.defaultPrevented) return;
  // Wait a tick: a disabled button would drop its value from the form.
  setTimeout(() => {
    button.dataset.label = button.textContent;
    button.textContent = 'Working…';
    button.disabled = true;
  }, 0);
});
window.addEventListener('pageshow', () => {
  for (const button of document.querySelectorAll('button[data-label]')) {
    button.textContent = button.dataset.label;
    button.disabled = false;
  }
});

// A menu that would run off the screen opens toward the other side.
document.addEventListener('toggle', (event) => {
  const panel = event.target.matches('.menu[open]') && event.target.querySelector('.dropdown-panel');
  if (!panel) return;
  panel.style.left = panel.style.right = '';
  const box = panel.getBoundingClientRect();
  if (box.right > document.documentElement.clientWidth) { panel.style.left = 'auto'; panel.style.right = '0'; }
  else if (box.left < 0) { panel.style.right = 'auto'; panel.style.left = '0'; }
}, true);
