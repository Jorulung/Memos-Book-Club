// Barcode scanning. Camera frames are decoded here and never uploaded.
(() => {
  const $ = (id) => document.getElementById(id);
  const { mode, token } = $('scanner').dataset;
  const seen = new Set();
  let busy = false;
  let book = null;
  let controls = null;

  const say = (text) => { $('status').textContent = text; };

  function done(message) {
    $('match').hidden = true;
    book = null;
    busy = false;
    say(message);
  }

  async function found(isbn) {
    if (mode === 'check') return location.assign('/want?q=' + encodeURIComponent(isbn));
    if (mode === 'add') return location.assign('/books/add?q=' + encodeURIComponent(isbn));
    busy = true;
    say('Looking up ' + isbn + '…');
    try {
      const res = await fetch('/scan/lookup?isbn=' + encodeURIComponent(isbn));
      if (res.status === 404) return done(isbn + ' was not found. Add it by hand from the Add page.');
      if (!res.ok) throw new Error();
      book = await res.json();
    } catch {
      seen.delete(isbn);
      return done('Lookup failed. Scan it again.');
    }
    $('match-text').textContent = book.title + (book.authors ? ' by ' + book.authors : '') +
      (book.duplicate ? ' (already in your library)' : '');
    $('add').textContent = book.duplicate ? 'Add anyway' : 'Add';
    $('match').hidden = false;
    say('Is this the book?');
  }

  $('add').addEventListener('click', async () => {
    const body = new URLSearchParams({
      _token: token, shelf: '1', title: book.title, authors: book.authors, year: book.year, isbn: book.isbn, cover_url: book.cover_url,
      owned: $('owned').checked ? 'on' : '', anyway: book.duplicate ? '1' : '',
    });
    $('add').disabled = true;
    try {
      const res = await fetch('/books', { method: 'POST', body });
      if (res.status !== 204) throw new Error();
      const item = document.createElement('li');
      item.textContent = book.title;
      $('added').prepend(item);
      done('Added. Scan the next book.');
    } catch {
      say('Could not save. Try again, or reload the page.');
    }
    $('add').disabled = false;
  });

  $('skip').addEventListener('click', () => done('Skipped. Scan the next book.'));

  $('manual').addEventListener('submit', (event) => {
    event.preventDefault();
    const isbn = $('isbn').value.replace(/[\s-]/g, '');
    if (busy || !isbn) return;
    $('isbn').value = '';
    found(isbn);
  });

  function noCamera(reason) {
    $('video').hidden = true;
    say(reason);
    $('isbn').focus();
  }

  async function start() {
    if (!window.isSecureContext) return noCamera('The camera needs HTTPS (or localhost). Type the ISBN instead.');
    try {
      const reader = new ZXingBrowser.BrowserMultiFormatOneDReader();
      controls = await reader.decodeFromConstraints({ video: { facingMode: 'environment' } }, $('video'), (result) => {
        const code = result && result.getText();
        // Book barcodes are EAN-13 starting 978 or 979.
        if (!code || busy || seen.has(code) || !/^97[89]\d{10}$/.test(code)) return;
        seen.add(code);
        found(code);
      });
      if (!busy) say('Point the camera at the barcode.');
    } catch {
      noCamera('No camera access. Type the ISBN instead.');
    }
  }

  window.addEventListener('pagehide', () => controls && controls.stop());
  // Coming back with the Back button needs a fresh camera.
  window.addEventListener('pageshow', (event) => event.persisted && location.reload());
  start();
})();
