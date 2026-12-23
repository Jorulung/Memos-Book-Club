// Tells the server the browser's time zone, so "today" is right.
document.cookie = 'tz=' + Intl.DateTimeFormat().resolvedOptions().timeZone + '; path=/; max-age=31536000; SameSite=Lax';

// Choosing a sort order applies it right away.
document.addEventListener('change', (event) => {
  if (event.target.matches('select[data-autosubmit]')) event.target.form.requestSubmit();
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
