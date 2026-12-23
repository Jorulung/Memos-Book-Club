// Barcode scanning. Camera frames and photos are decoded here and never uploaded.
(() => {
  const $ = (id) => document.getElementById(id);
  const { mode, token } = $('scanner').dataset;
  const seen = new Set();
  let busy = false;
  let book = null;
  let stop = () => {};

  const say = (text) => { $('status').textContent = text; };
  // Book barcodes are EAN-13 starting 978 or 979.
  const isBook = (code) => /^97[89]\d{10}$/.test(code);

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

  // The browser's own detector is better with blurry frames. Not every browser has one.
  const nativeDetector = (async () => {
    try {
      const formats = await window.BarcodeDetector.getSupportedFormats();
      return formats.includes('ean_13') ? new window.BarcodeDetector({ formats: ['ean_13'] }) : null;
    } catch {
      return null;
    }
  })();

  let reader = null;
  function zxing() {
    // Hint 2 limits the formats; 7 is EAN-13. Do not add "try harder" (3): in this
    // version it throws on frames without a barcode, which ends live scanning.
    reader = reader || new ZXingBrowser.BrowserMultiFormatOneDReader(
      new Map([[2, [7]]]), { delayBetweenScanAttempts: 100 });
    return reader;
  }

  // Returns the book barcode in a canvas, or null.
  async function decodeStill(canvas) {
    const detector = await nativeDetector;
    if (detector) {
      try {
        const hit = (await detector.detect(canvas)).find((c) => isBook(c.rawValue));
        if (hit) return hit.rawValue;
      } catch { /* try the other decoder */ }
    }
    try {
      const code = zxing().decodeFromCanvas(canvas).getText();
      return isBook(code) ? code : null;
    } catch {
      return null;
    }
  }

  // A photo from the camera app is focused properly, unlike many video streams.
  $('photo').addEventListener('change', async (event) => {
    const file = event.target.files[0];
    event.target.value = ''; // the same photo can be chosen again
    if (!file || busy) return;
    say('Reading the photo…');
    let code = null;
    try {
      const bitmap = await createImageBitmap(file);
      // Some barcodes are only read at a smaller size, or turned a quarter.
      for (const [size, turned] of [[2000, false], [1200, false], [800, false], [2000, true], [1200, true]]) {
        const scale = Math.min(1, size / Math.max(bitmap.width, bitmap.height));
        const w = Math.round(bitmap.width * scale);
        const h = Math.round(bitmap.height * scale);
        const canvas = document.createElement('canvas');
        canvas.width = turned ? h : w;
        canvas.height = turned ? w : h;
        const context = canvas.getContext('2d');
        if (turned) {
          context.translate(h, 0);
          context.rotate(Math.PI / 2);
        }
        context.drawImage(bitmap, 0, 0, w, h);
        if ((code = await decodeStill(canvas))) break;
      }
      bitmap.close();
    } catch { /* not an image the browser can open */ }
    if (!code) return say('No book barcode found. Fill more of the photo with it and avoid glare.');
    seen.add(code);
    found(code);
  });

  function onLive(code) {
    if (!code || busy || seen.has(code) || !isBook(code)) return;
    seen.add(code);
    found(code);
  }

  // Focus, zoom and light, on the cameras that let a page control them.
  async function tune(stream) {
    const track = stream.getVideoTracks()[0];
    const can = track.getCapabilities ? track.getCapabilities() : {};
    const apply = (setting) => track.applyConstraints({ advanced: [setting] }).catch(() => {});
    if (can.focusMode && can.focusMode.includes('continuous')) await apply({ focusMode: 'continuous' });
    if (can.zoom) {
      // Zooming lets you hold the book far enough away to be in focus.
      const zoom = $('zoom');
      zoom.min = can.zoom.min;
      zoom.max = Math.min(can.zoom.max, can.zoom.min * 5);
      zoom.step = can.zoom.step || 0.1;
      zoom.value = track.getSettings().zoom || can.zoom.min;
      zoom.addEventListener('input', () => apply({ zoom: Number(zoom.value) }));
      $('zoom-label').hidden = false;
    }
    if (can.torch) {
      let on = false;
      $('torch').addEventListener('click', () => {
        on = !on;
        apply({ torch: on });
        $('torch').setAttribute('aria-pressed', on);
      });
      $('torch').hidden = false;
    }
  }

  function noCamera(reason) {
    $('video').hidden = true;
    say(reason);
  }

  async function start() {
    if (!window.isSecureContext) return noCamera('The live camera needs HTTPS (or localhost). Take a photo or type the ISBN.');
    const video = $('video');
    // Without a size many phones send 640x480, too coarse for thin bars.
    const constraints = { video: { facingMode: 'environment', width: { ideal: 1920 }, height: { ideal: 1080 } } };
    try {
      const detector = await nativeDetector;
      if (detector) {
        const stream = await navigator.mediaDevices.getUserMedia(constraints);
        let running = true;
        stop = () => { running = false; stream.getTracks().forEach((t) => t.stop()); };
        video.srcObject = stream;
        await video.play();
        const look = async () => {
          if (!running) return;
          try {
            for (const c of await detector.detect(video)) onLive(c.rawValue);
          } catch { /* a frame was not ready */ }
          setTimeout(look, 100);
        };
        look();
      } else {
        const controls = await zxing().decodeFromConstraints(constraints, video, (result) => onLive(result && result.getText()));
        stop = () => controls.stop();
      }
      if (!busy) say('Point the camera at the barcode.');
      await tune(video.srcObject);
    } catch {
      stop();
      noCamera('No camera access. Take a photo or type the ISBN.');
    }
  }

  window.addEventListener('pagehide', () => stop());
  // Coming back with the Back button needs a fresh camera.
  window.addEventListener('pageshow', (event) => event.persisted && location.reload());
  start();
})();
