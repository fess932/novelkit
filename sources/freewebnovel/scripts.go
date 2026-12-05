package freewebnovel

// The scripts below run inside the site's pages. Each is a function: the
// "ready" ones are polled until they return true, the others return what the
// Go side decodes. Keeping the selectors here, in one place, is what makes a
// layout change a one-file fix.

// jsBookReady: the book page has rendered its details.
const jsBookReady = `() => document.readyState !== 'loading' && !!document.querySelector('.m-desc h1.tit, .m-info')`

// jsBook reads a book page.
const jsBook = `() => {
	const text = (el) => el ? el.textContent.replace(/\s+/g, ' ').trim() : '';
	const item = (icon) => {
		const span = document.querySelector('.m-imgtxt .txt .glyphicon-' + icon);
		return span ? span.closest('.item') : null;
	};
	const links = (icon) => {
		const it = item(icon);
		return it ? Array.from(it.querySelectorAll('.right a')).map(text).filter(Boolean) : [];
	};

	const inner = document.querySelector('.m-desc .txt .inner');
	const paragraphs = inner ? Array.from(inner.querySelectorAll('p')).map(text).filter(Boolean) : [];
	// The blurb is cut into <p>s mid-sentence; a paragraph that does not end a
	// sentence is glued back to the next one.
	let description = '';
	for (const p of paragraphs) {
		if (!description) description = p;
		else if (/[.!?…"”')\]]$/.test(description)) description += '\n' + p;
		else description += ' ' + p;
	}
	if (!description && inner) description = text(inner);

	const img = document.querySelector('.m-imgtxt .pic img');
	const root = document.getElementById('indexListPage');
	const num = (name) => root ? parseInt(root.getAttribute(name), 10) || 0 : 0;

	return {
		title: text(document.querySelector('.m-desc h1.tit')) ||
			(document.querySelector('meta[property="og:title"]') || {}).content || '',
		authors: links('user'),
		genres: links('th-list'),
		status: text(item('time') && item('time').querySelector('.right')),
		originalLang: text(item('globe') && item('globe').querySelector('.right')),
		description: description,
		cover: img ? img.src : '',
		totalChapters: num('data-total-chapters'),
		pageSize: num('data-page-size'),
		totalPages: num('data-total-page'),
	};
}`

// jsChapterPage asks for one page of the chapter list, exactly as the site's
// own pager does, and returns the links on it.
const jsChapterPage = `async (path, page, size) => {
	const url = new URL(path, location.origin);
	url.searchParams.set('ajax', 'chapters');
	url.searchParams.set('page', page);
	url.searchParams.set('pageSize', size);
	const resp = await fetch(url, {headers: {'X-Requested-With': 'XMLHttpRequest'}, credentials: 'same-origin'});
	if (!resp.ok) throw new Error('chapter list: HTTP ' + resp.status);
	const data = await resp.json();
	if (!data || data.code !== 200) throw new Error('chapter list: unexpected answer');
	const doc = new DOMParser().parseFromString('<ul>' + (data.html || '') + '</ul>', 'text/html');
	const items = Array.from(doc.querySelectorAll('a[href]')).map((a) => ({
		href: a.getAttribute('href').replace(/^https?:\/\/[^/]+/, '').replace(/[?#].*$/, ''),
		title: (a.getAttribute('title') || a.textContent || '').replace(/\s+/g, ' ').trim(),
	}));
	return {totalPage: parseInt(data.totalPage, 10) || 1, items: items};
}`

// jsChapterReady: the chapter text is in place and in order. The site serves
// paragraphs shuffled at times and restores them with a script; if that script
// is late, it is nudged.
const jsChapterReady = `() => {
	if (document.readyState === 'loading') return false;
	const a = document.getElementById('article');
	if (!a) return document.readyState === 'complete';
	if (a.getAttribute('data-reader-order') === 'pending') {
		if (window.FnwReaderContentOrder) window.FnwReaderContentOrder.restore(a);
		return false;
	}
	return true;
}`

// jsChapter takes the chapter text out of the page: what a reader sees, minus
// ads, hidden blocks and the heading (the book builds its own).
const jsChapter = `() => {
	const a = document.getElementById('article');
	if (!a) return {state: 'missing'};
	if (a.getAttribute('data-reader-order') === 'error') return {state: 'error'};
	if (a.getAttribute('data-reader-order') === 'pending') return {state: 'pending'};

	const meta = document.querySelector('meta[property="og:novel:chapter_name"]');
	let title = meta ? meta.content : '';
	const skip = '.reader-ad-skip, [data-reader-order-anchor], [data-fnw-placement], ' +
		'script, style, iframe, ins, noscript, .ads, .read-ads';
	const out = [];
	let headingTaken = false;
	for (const node of Array.from(a.childNodes)) {
		if (node.nodeType === Node.TEXT_NODE) {
			const t = node.textContent.trim();
			if (t) out.push('<p>' + t.replace(/&/g, '&amp;').replace(/</g, '&lt;') + '</p>');
			continue;
		}
		if (node.nodeType !== Node.ELEMENT_NODE) continue;
		if (node.matches(skip)) continue;
		const cs = getComputedStyle(node);
		if (cs.display === 'none' || cs.visibility === 'hidden') continue;
		if (!headingTaken && /^H[1-6]$/.test(node.tagName)) {
			headingTaken = true;
			if (!title) title = node.textContent.trim();
			continue;
		}
		const copy = node.cloneNode(true);
		copy.querySelectorAll(skip).forEach((n) => n.remove());
		if (!copy.textContent.trim() && !copy.querySelector('img')) continue;
		copy.querySelectorAll('img').forEach((img) => {
			const src = img.getAttribute('data-src') || img.getAttribute('src');
			if (src) img.setAttribute('src', new URL(src, location.href).href);
		});
		// The reader's bookkeeping (a copy of every paragraph's text, among
		// others) would only bloat the cache.
		[copy, ...copy.querySelectorAll('*')].forEach((el) => {
			for (const at of Array.from(el.attributes)) {
				if (!['src', 'alt', 'href'].includes(at.name)) el.removeAttribute(at.name);
			}
		});
		out.push(copy.outerHTML);
	}
	return {state: 'ok', title: title.replace(/\s+/g, ' ').trim(), html: out.join('\n')};
}`

// jsSearchReady: the search page has rendered.
const jsSearchReady = `() => document.readyState !== 'loading' && !!document.querySelector('.col-content, .row-box')`

// jsSearch reads the search results.
const jsSearch = `() => Array.from(document.querySelectorAll('.li-row')).map((row) => {
	const a = row.querySelector('h3.tit a[href]');
	if (!a) return null;
	const m = a.getAttribute('href').match(/\/novel\/([^/?#]+)/);
	if (!m) return null;
	const img = row.querySelector('.pic img');
	const genres = Array.from(row.querySelectorAll('.glyphicon-th-list'))
		.flatMap((s) => Array.from(s.closest('.item').querySelectorAll('.right a')))
		.map((x) => x.textContent.trim()).filter(Boolean);
	const count = row.querySelector('a.chapter .s1');
	return {
		slug: m[1],
		title: (a.getAttribute('title') || a.textContent).trim(),
		genres: genres,
		cover: img ? img.src : '',
		chapters: count ? parseInt(count.textContent, 10) || 0 : 0,
	};
}).filter(Boolean)`

// jsFetch downloads a file from inside the page and returns it as base64.
const jsFetch = `async (url) => {
	const resp = await fetch(url, {credentials: 'include'});
	if (!resp.ok) return {status: resp.status};
	const blob = await resp.blob();
	const data = await new Promise((resolve, reject) => {
		const r = new FileReader();
		r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ''));
		r.onerror = () => reject(r.error);
		r.readAsDataURL(blob);
	});
	return {status: resp.status, type: blob.type || resp.headers.get('Content-Type') || '', data: data};
}`
