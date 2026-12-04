(() => {
  const changes = [...document.querySelectorAll('.text-block.changed')];
  const previous = document.getElementById('previous');
  const next = document.getElementById('next');
  const position = document.getElementById('position');
  let current = -1;
  previous.disabled = next.disabled = changes.length === 0;
  function step(direction) {
    if (!changes.length) return;
    if (current >= 0) changes[current].classList.remove('active');
    current = current < 0 ? (direction > 0 ? 0 : changes.length - 1) :
      (current + direction + changes.length) % changes.length;
    const change = changes[current];
    change.classList.add('active');
    change.focus({preventScroll:true});
    change.scrollIntoView({block:'center'});
    position.textContent = `${current + 1} / ${changes.length}`;
  }
  previous.addEventListener('click', () => step(-1));
  next.addEventListener('click', () => step(1));
  document.getElementById('expand').addEventListener('change', event => {
    document.querySelectorAll('.text-fold').forEach(fold => { fold.open = event.target.checked; });
  });
  document.querySelectorAll('.copy').forEach(button => {
    button.addEventListener('click', async () => {
      const source = document.getElementById(button.dataset.copy);
      const status = button.closest('.text-comparison').querySelector('.copy-status');
      try {
        await navigator.clipboard.writeText(source.textContent);
        status.textContent = status.dataset.success;
      } catch {
        const fallback = document.createElement('textarea');
        fallback.value = source.textContent;
        source.after(fallback);
        fallback.focus();
        fallback.select();
        status.textContent = status.dataset.failure;
      }
    });
  });
})();
