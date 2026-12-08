(function () {
  'use strict';

  const track = document.getElementById('track');
  if (!track) return;

  const slides = Array.from(track.querySelectorAll('.slide'));
  if (slides.length === 0) return;

  const prevBtn = document.getElementById('prev');
  const nextBtn = document.getElementById('next');
  const dotContainer = document.getElementById('dots');
  const dots = dotContainer ? Array.from(dotContainer.querySelectorAll('.dot')) : [];
  const descPanel = document.getElementById('desc');
  const scrollHint = document.getElementById('scroll-hint');
  // Per-slide descriptions, rendered server-side into inert <template>s.
  const descSrcs = Array.from(document.querySelectorAll('template.desc-src'));

  let current = 0;
  let scrolledPast = false;

  if (scrollHint) {
    window.addEventListener('scroll', () => {
      scrolledPast = window.scrollY > 60;
      syncScrollHint();
    }, { passive: true });

    scrollHint.addEventListener('click', () => {
      document.getElementById('desc').scrollIntoView({ behavior: 'smooth' });
    });
  }

  function syncScrollHint() {
    if (!scrollHint) return;
    const src = descSrcs[current];
    const hasDesc = !!(src && src.content.hasChildNodes());
    scrollHint.classList.toggle('scroll-hint--visible', hasDesc && !scrolledPast);
  }

  // ── Active slide tracking ──────────────────────────────────────────────────

  const observer = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (entry.isIntersecting && entry.intersectionRatio >= 0.5) {
          const idx = slides.indexOf(entry.target);
          if (idx !== -1 && idx !== current) setActive(idx);
        }
      });
    },
    { root: track, threshold: 0.5 }
  );

  slides.forEach((s) => observer.observe(s));

  // ── State ──────────────────────────────────────────────────────────────────

  function setActive(idx) {
    current = idx;

    dots.forEach((d, i) => {
      const active = i === idx;
      d.classList.toggle('dot--active', active);
      d.setAttribute('aria-selected', active ? 'true' : 'false');
    });

    if (prevBtn) prevBtn.disabled = idx === 0;
    if (nextBtn) nextBtn.disabled = idx === slides.length - 1;

    const carousel = document.getElementById('carousel');
    if (carousel) carousel.dataset.theme = slides[idx].dataset.theme || 'dark';

    updateDesc(idx);
  }

  function updateDesc(idx) {
    const src = descSrcs[idx];
    if (!descPanel || !src) return;
    descPanel.replaceChildren(src.content.cloneNode(true));
    descPanel.style.color = src.dataset.fg || '';
    // Extend the description background across the full page width by
    // setting it on both the panel and body (carousel has its own bg).
    descPanel.style.backgroundColor = src.dataset.bg || '';
    document.body.style.backgroundColor = src.dataset.bg || '#0d0d0f';
    syncScrollHint();
  }

  function goTo(idx) {
    idx = Math.max(0, Math.min(idx, slides.length - 1));
    slides[idx].scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'start' });
  }

  // ── Navigation ─────────────────────────────────────────────────────────────

  if (prevBtn) prevBtn.addEventListener('click', () => goTo(current - 1));
  if (nextBtn) nextBtn.addEventListener('click', () => goTo(current + 1));

  dots.forEach((d, i) => d.addEventListener('click', () => goTo(i)));

  // Leave arrows alone when they mean something else: modifier shortcuts
  // (e.g. Alt+Left for browser back), text editing, and scrolling inside
  // the description panel.
  function arrowsBelongElsewhere(e) {
    if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return true;
    const t = e.target;
    if (!(t instanceof Element)) return false;
    if (t.isContentEditable || t.closest('input, textarea, select')) return true;
    return !!(descPanel && descPanel.contains(t));
  }

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    if (arrowsBelongElsewhere(e)) return;
    e.preventDefault();
    goTo(current + (e.key === 'ArrowLeft' ? -1 : 1));
  });

  // ── Init ───────────────────────────────────────────────────────────────────

  setActive(0);
})();
