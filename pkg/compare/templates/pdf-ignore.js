// 忽略区域编辑只生成重新比较所需的参数，不修改报告中的原始结论。
document.querySelectorAll('.ignore-editor').forEach(editor => {
  let initialized = false;
  editor.addEventListener('toggle', () => {
    if (!editor.open || initialized) return;
    initialized = true;
    const section = editor.closest('.comparison');
    const list = editor.querySelector('.ignore-rules');
    const original = Array.from(list.children).map(row => ({
      page: Number(row.dataset.page), x: Number(row.dataset.x), y: Number(row.dataset.y),
      width: Number(row.dataset.width), height: Number(row.dataset.height),
    }));
    let rules = original.map(rule => ({...rule}));
    let revision = 0, drag = null;
    const enable = editor.querySelector('.ignore-enable');
    const scope = editor.querySelector('.ignore-scope');
    const output = editor.querySelector('.ignore-output');
    const message = editor.querySelector('.ignore-message');
    const copy = editor.querySelector('.ignore-copy');
    const download = editor.querySelector('.ignore-download');
    const namespace = 'http://www.w3.org/2000/svg';
    const maps = Array.from(section.querySelectorAll('[data-pdf-page]')).map(container => {
      const svg = document.createElementNS(namespace, 'svg');
      const width = Number(container.dataset.widthMm), height = Number(container.dataset.heightMm);
      svg.classList.add('ignore-select-map');
      svg.setAttribute('viewBox', '0 0 ' + width + ' ' + height);
      svg.setAttribute('preserveAspectRatio', 'none');
      svg.setAttribute('aria-label', reportMessage('jsSelectIgnore', {page: container.dataset.pdfPage}));
      container.append(svg);
      return {container, svg, width, height, page: Number(container.dataset.pdfPage)};
    });
    const rectangle = (svg, rule, className) => {
      const rect = document.createElementNS(namespace, 'rect');
      rect.setAttribute('class', className);
      for (const key of ['x', 'y', 'width', 'height']) rect.setAttribute(key, rule[key]);
      svg.append(rect);
      return rect;
    };
    function refresh() {
      revision++;
      list.replaceChildren();
      rules.forEach((rule, index) => {
        const row = document.createElement('li');
        row.textContent = (rule.page === 0 ? reportMessage('allPages') : reportMessage('jsOriginalPage', {page: rule.page})) +
          ': ' + [rule.x, rule.y, rule.width, rule.height].join(', ') + ' mm';
        const remove = document.createElement('button');
        remove.type = 'button';
        remove.textContent = reportMessage('jsRemove');
        remove.setAttribute('aria-label', reportMessage('jsRemoveIgnore', {region: index + 1}));
        remove.addEventListener('click', () => { rules.splice(index, 1); refresh(); });
        row.append(remove);
        list.append(row);
      });
      output.value = rules.map(rule => '--ignore-region "' + rule.page + ':' +
        [rule.x, rule.y, rule.width, rule.height].join(',') + '"').join(' ');
      copy.disabled = download.disabled = rules.length === 0;
      editor.querySelector('.ignore-empty').classList.toggle('hidden', rules.length > 0);
      for (const map of maps) {
        map.svg.querySelectorAll('.ignore-saved').forEach(rect => rect.remove());
        rules.filter(rule => rule.page === 0 || rule.page === map.page)
          .forEach(rule => rectangle(map.svg, rule, 'ignore-saved'));
      }
      message.textContent = rules.length ? reportMessage('jsIgnoreCount', {count: rules.length}) :
        reportMessage('jsNoIgnore');
    }
    function cancelDrag() {
      if (!drag) return;
      const active = drag;
      drag = null;
      active.rect.remove();
      if (active.map.svg.hasPointerCapture(active.pointer)) active.map.svg.releasePointerCapture(active.pointer);
    }
    for (const map of maps) {
      const point = event => {
        const bounds = map.svg.getBoundingClientRect();
        return {
          x: Math.max(0, Math.min(map.width, (event.clientX - bounds.left) / bounds.width * map.width)),
          y: Math.max(0, Math.min(map.height, (event.clientY - bounds.top) / bounds.height * map.height)),
        };
      };
      const updateDrag = event => {
        if (!drag || drag.map !== map || event.pointerId !== drag.pointer) return;
        drag.end = point(event);
        const bounds = {
          x: Math.min(drag.start.x, drag.end.x), y: Math.min(drag.start.y, drag.end.y),
          width: Math.abs(drag.start.x - drag.end.x), height: Math.abs(drag.start.y - drag.end.y),
        };
        for (const key of ['x', 'y', 'width', 'height']) drag.rect.setAttribute(key, bounds[key]);
      };
      map.svg.addEventListener('pointerdown', event => {
        if (!enable.checked || event.button !== 0 || !event.isPrimary) return;
        const image = map.container.querySelector('img');
        if (!image.complete || !image.naturalWidth) {
          message.textContent = reportMessage('jsImageNotLoaded');
          return;
        }
        event.preventDefault();
        cancelDrag();
        const start = point(event);
        drag = {
          map, start, end: start, pointer: event.pointerId,
          page: scope.value === 'all' ? 0 : map.page,
          rect: rectangle(map.svg, {x: start.x, y: start.y, width: 0, height: 0}, 'ignore-draft'),
        };
        map.svg.setPointerCapture(event.pointerId);
      });
      map.svg.addEventListener('pointermove', updateDrag);
      map.svg.addEventListener('pointerup', event => {
        if (!drag || drag.map !== map || event.pointerId !== drag.pointer) return;
        updateDrag(event);
        const active = drag, bounds = map.svg.getBoundingClientRect();
        cancelDrag();
        if (Math.abs(active.start.x - active.end.x) / map.width * bounds.width < 3 ||
            Math.abs(active.start.y - active.end.y) / map.height * bounds.height < 3) {
          message.textContent = reportMessage('jsRegionTooSmall');
          return;
        }
        // 向外取整到 0.001 mm，避免舍入后漏掉选框边缘。
        const x = Math.floor(Math.min(active.start.x, active.end.x) * 1000) / 1000;
        const y = Math.floor(Math.min(active.start.y, active.end.y) * 1000) / 1000;
        const right = Math.ceil(Math.max(active.start.x, active.end.x) * 1000) / 1000;
        const bottom = Math.ceil(Math.max(active.start.y, active.end.y) * 1000) / 1000;
        rules.push({page: active.page, x, y,
          width: Math.round((right - x) * 1000) / 1000, height: Math.round((bottom - y) * 1000) / 1000});
        refresh();
      });
      const cancelPointer = event => {
        if (drag && drag.map === map && drag.pointer === event.pointerId) cancelDrag();
      };
      map.svg.addEventListener('pointercancel', cancelPointer);
      map.svg.addEventListener('lostpointercapture', cancelPointer);
    }
    enable.disabled = maps.length === 0;
    enable.addEventListener('change', () => {
      cancelDrag();
      section.classList.toggle('ignore-selecting', enable.checked);
      message.textContent = reportMessage(enable.checked ? 'jsSelectionEnabled' : 'jsSelectionDisabled');
    });
    document.addEventListener('keydown', event => {
      if (event.key === 'Escape' && drag) { cancelDrag(); message.textContent = reportMessage('jsSelectionCanceled'); }
    });
    selector.addEventListener('change', cancelDrag);
    only.addEventListener('change', cancelDrag);
    editor.querySelector('.ignore-reset').addEventListener('click', () => {
      cancelDrag();
      rules = original.map(rule => ({...rule}));
      refresh();
    });
    copy.addEventListener('click', async () => {
      const text = output.value, request = revision;
      try {
        if (!navigator.clipboard || !navigator.clipboard.writeText) throw new Error('clipboard unavailable');
        await navigator.clipboard.writeText(text);
        if (request === revision) message.textContent = reportMessage('jsIgnoreCopied');
      } catch (error) {
        if (request !== revision) return;
        output.focus();
        output.select();
        let copied = false;
        try { copied = document.execCommand('copy'); } catch (fallbackError) { /* 保留选区供手工复制。 */ }
        message.textContent = reportMessage(copied ? 'jsIgnoreCopied' : 'jsManualCopy');
      }
    });
    download.addEventListener('click', () => {
      const uri = URL.createObjectURL(new Blob([output.value + '\n'], {type: 'text/plain;charset=utf-8'}));
      const link = document.createElement('a');
      link.href = uri;
      link.download = 'pdf-ignore-regions-target-' + editor.dataset.target + '.txt';
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(uri), 1000);
      message.textContent = reportMessage('jsIgnoreDownloaded');
    });
    refresh();
    if (!maps.length) message.textContent = reportMessage('jsNoSelectablePages');
  });
});
