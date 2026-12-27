"use strict";

(function() {
    const text = document.body.dataset;
    const body = document.querySelector('#main_data .opennamu_main');
    const path = location.pathname;

    function make(tag, class_name, children) {
        const element = document.createElement(tag);
        if(class_name) {
            element.className = class_name;
        }
        element.append(...(children || []));
        return element;
    }

    function setup_menu() {
        const menu = document.getElementById('menu');
        if(!menu) {
            return;
        }
        const links = [...menu.querySelectorAll('.menu_item_link')];
        const edit = links.find((link) => link.pathname.startsWith('/edit/'));
        if(!edit) {
            return;
        }
        edit.classList.add('gw_primary');
        const rest = [];
        for(const link of links) {
            if(link.pathname.startsWith('/topic/')) {
                link.textContent = text.discussion;
            } else if(link !== edit && !/^\/(history|xref|w)\//.test(link.pathname)) {
                rest.push(link);
            }
        }
        if(rest.length > 0) {
            const summary = make('summary', '', ['⋯']);
            summary.setAttribute('aria-label', text.other);
            menu.append(make('details', 'gw_menu', [summary, make('div', '', rest)]));
        }
    }

    function setup_menu_close() {
        document.addEventListener('click', (event) => {
            for(const menu of document.querySelectorAll('.gw_menu[open]')) {
                if(!menu.contains(event.target)) {
                    menu.open = false;
                }
            }
        });
        document.addEventListener('keydown', (event) => {
            if(event.key === 'Escape') {
                document.querySelectorAll('.gw_menu[open]').forEach((menu) => { menu.open = false; });
            }
        });
    }

    function setup_toc() {
        const left = document.getElementById('gw_left');
        const toc = document.getElementById('toc');
        if(!toc || !toc.classList.contains('opennamu_TOC')) {
            for(const link of [...left.querySelectorAll('a'), ...document.querySelectorAll('.gw_nav_link')]) {
                const target = link.pathname;
                if(path === target || (target === '/recent_changes' && path.startsWith('/recent_change'))) {
                    link.classList.add('gw_on');
                }
            }
            return;
        }

        const items = [];
        left.replaceChildren(make('strong', '', [toc.querySelector('summary').textContent]));
        for(const entry of toc.querySelectorAll('.opennamu_TOC_list')) {
            const source = entry.querySelector('a');
            const target = document.getElementById(decodeURIComponent(source.hash.slice(1)));
            const link = make('a', '', [entry.textContent.replace(source.textContent, '').trim()]);
            link.href = source.getAttribute('href');
            link.style.paddingLeft = 13 + 14 * (source.hash.split('.').length - 1) + 'px';
            left.append(link);
            if(target) {
                items.push([target, link]);
            }
        }
        document.body.classList.add('gw_has_toc');
        if(matchMedia('(max-width: 900px)').matches) {
            toc.open = false;
        }

        let waiting = false;
        const mark = () => {
            waiting = false;
            let current = items[0];
            for(const item of items) {
                if(item[0].getClientRects().length > 0 && item[0].getBoundingClientRect().top < 120) {
                    current = item;
                }
            }
            items.forEach((item) => item[1].classList.toggle('gw_on', item === current));
        };
        addEventListener('scroll', () => {
            if(!waiting) {
                waiting = true;
                requestAnimationFrame(mark);
            }
        }, { passive: true });
        mark();
    }

    function is_blank(node) {
        return node.nodeName === 'BR' || (node.nodeType === Node.TEXT_NODE && node.textContent.trim() === '');
    }

    function setup_infobox() {
        const render = document.getElementById('opennamu_render_complete');
        if(!render || !/^\/w(_from)?\//.test(path)) {
            return;
        }
        const nodes = [];
        for(const node of render.childNodes) {
            if(node.nodeType === Node.ELEMENT_NODE) {
                if(node.matches('.opennamu_TOC, .opennamu_heading_folding')) {
                    break;
                }
                if(node.matches('.opennamu_category')) {
                    nodes.length = 0;
                    continue;
                }
            }
            nodes.push(node);
        }
        const box = nodes.find((node) => {
            const cells = node.nodeType === Node.ELEMENT_NODE && node.matches('.table_safe') ? node.querySelectorAll('tr:first-child > th') : [];
            return cells.length === 2 && cells[0].textContent.trim() !== '' && cells[1].textContent.trim() === '';
        });
        if(!box) {
            return;
        }
        const words = nodes.filter((node) => node !== box);
        while(words.length > 0 && is_blank(words[0])) {
            words.shift().remove();
        }
        while(words.length > 0 && is_blank(words[words.length - 1])) {
            words.pop().remove();
        }
        const cells = box.querySelectorAll('tr:first-child > th');
        cells[1].remove();
        cells[0].colSpan = 2;
        box.querySelector('table').classList.add('gw_infobox');
        const place = document.createComment('');
        box.before(place);
        place.replaceWith(make('div', 'gw_lead', [make('div', 'gw_lead_text', words), box]));
        const toc = document.getElementById('toc');
        if(toc && matchMedia('(max-width: 900px)').matches) {
            render.querySelector('.gw_lead').before(toc);
        }
    }

    function setup_table() {
        for(const table of document.querySelectorAll('.opennamu_render_complete table:not(.gw_infobox)')) {
            const rows = [...table.rows];
            const heads = rows.length > 1 ? [...rows[0].cells] : [];
            const regular = heads.length > 1 && heads.every((cell) => cell.nodeName === 'TH') && rows.every((row) => {
                return row.cells.length === heads.length && [...row.cells].every((cell) => cell.colSpan === 1 && cell.rowSpan === 1);
            });
            if(!regular) {
                continue;
            }
            table.classList.add('gw_table', heads.length === 3 ? 'gw_table_3' : 'gw_table_wide');
            for(const row of rows.slice(1)) {
                [...row.cells].forEach((cell, index) => { cell.dataset.label = heads[index].textContent.trim(); });
            }
        }
    }

    function setup_heading() {
        for(const link of document.querySelectorAll('.opennamu_heading_folding > summary a[href="#toc"]')) {
            link.textContent = link.textContent.replace(/\.$/, '');
        }
    }

    function setup_recent() {
        if(!body || !/^\/recent_changes?(\/|$)/.test(path)) {
            return;
        }
        const filter = make('nav', 'gw_filter');
        while(body.firstChild && (is_blank(body.firstChild) || body.firstChild.nodeName === 'A')) {
            const node = body.firstChild;
            node.remove();
            if(node.nodeName === 'A') {
                node.textContent = node.textContent.replace(/^\(|\)$/g, '');
                const kind = path.split('/')[3] || 'normal';
                node.classList.toggle('gw_on', node.pathname === '/recent_change/1/' + kind);
                filter.append(node);
            }
        }
        body.prepend(filter);

        for(const title of body.querySelectorAll('h2')) {
            const date = new Date(title.textContent + 'T00:00:00');
            title.className = 'gw_date';
            if(!Number.isNaN(date.getTime())) {
                title.textContent = date.toLocaleDateString(document.documentElement.lang, { dateStyle: 'long' });
            }
        }

        for(const item of body.querySelectorAll('.opennamu_recent_change')) {
            const doc = item.querySelector(':scope > a');
            const right = item.querySelector(':scope > div');
            const tool = right && right.querySelector('a[href^="/history_tool/"]');
            if(!doc || !tool) {
                continue;
            }
            const parts = [[]];
            for(const node of [...right.childNodes]) {
                if(node.nodeType === Node.TEXT_NODE) {
                    node.textContent.split(' | ').forEach((piece, index) => {
                        if(index > 0) {
                            parts.push([]);
                        }
                        if(piece.trim() !== '') {
                            parts[parts.length - 1].push(piece.trim());
                        }
                    });
                } else {
                    parts[parts.length - 1].push(node);
                }
            }
            if(parts.length !== 6) {
                continue;
            }
            const size = right.querySelector(':scope > span');
            const amount = Number(size.textContent);
            const kind = parts[4].join('');
            const note = make('span', 'gw_note');
            const separator = item.querySelector(':scope > hr');
            if(kind !== text.edit) {
                note.append(make('span', 'gw_kind', [kind === 'r1' ? text.new : kind]));
            }
            while(separator && separator.nextSibling) {
                note.append(separator.nextSibling);
            }
            const diff = right.querySelector('a[href^="/diff/"]');
            if(diff) {
                diff.className = 'gw_act gw_diff';
                diff.textContent = text.compare;
            }
            const history = make('a', 'gw_act gw_hist', [text.history]);
            history.href = doc.getAttribute('href').replace(/^\/w\//, '/history/');
            const users = parts[3].filter((node) => typeof node === 'string' || !node.matches('[href^="/user_tool/"]'));
            item.parentNode.replaceWith(make('div', 'gw_row', [
                make('span', 'gw_time', [parts[5].join('').slice(0, 5)]),
                make('span', 'gw_doc', [doc]),
                note,
                make('span', 'gw_size' + (amount > 0 ? ' gw_plus' : amount < 0 ? ' gw_minus' : ''), [(amount > 0 ? '+' : '') + amount.toLocaleString()]),
                make('span', 'gw_user', users),
                diff || make('span', 'gw_diff'),
                history
            ]));
        }
    }

    function setup_side() {
        const side = document.getElementById('gw_side');
        if(!side) {
            return;
        }
        const target = document.getElementById('side_content');
        const cache = {};
        const load = async (name) => {
            if(!cache[name]) {
                const response = await fetch(name === 'edit' ? '/api/recent_change/10' : '/api/v2/bbs/recent/-1/10');
                const result = await response.json();
                const list = Array.isArray(result) ? result : result.data || [];
                const today = new Date().toLocaleDateString('sv-SE');
                cache[name] = list.filter((row) => name !== 'edit' || row[6] === '').map((row) => {
                    const link = make('a', '', [make('span', '', [row[1]]), make('time', '', [row[2].startsWith(today) ? row[2].slice(11, 16) : row[2].slice(5, 10)])]);
                    link.href = name === 'edit' ? '/w/' + encodeURIComponent(row[1]) : '/bbs/w/-1/' + encodeURIComponent(row[3]);
                    return link;
                });
            }
            if(side.querySelector('.gw_on').dataset.side === name) {
                target.replaceChildren(...cache[name]);
            }
        };
        const show = (name) => load(name).catch(() => { target.textContent = 'Error'; });
        for(const button of side.querySelectorAll('[data-side]')) {
            button.addEventListener('click', () => {
                side.querySelectorAll('[data-side]').forEach((item) => item.classList.toggle('gw_on', item === button));
                show(button.dataset.side);
            });
        }
        show('edit');
    }

    function setup_skin_set() {
        const target = document.getElementById('main_skin_set');
        if(!target || path !== '/change/skin_set') {
            return;
        }
        const names = {
            ko: ['시스템 설정 따르기', '밝게', '어둡게'],
            ja: ['システム設定に従う', 'ライト', 'ダーク'],
            en: ['Follow system', 'Light', 'Dark']
        }[document.documentElement.lang.slice(0, 2)] || ['Follow system', 'Light', 'Dark'];
        const system = localStorage.getItem('main_css_use_sys_darkmode') !== '0';
        const dark = /(?:^|; )main_css_darkmode=1/.test(document.cookie);
        const select = make('select');
        ['system', 'light', 'dark'].forEach((value, index) => {
            const option = make('option', '', [names[index]]);
            option.value = value;
            option.selected = value === (system ? 'system' : dark ? 'dark' : 'light');
            select.append(option);
        });
        select.addEventListener('change', () => {
            localStorage.setItem('main_css_use_sys_darkmode', select.value === 'system' ? '1' : '0');
            if(select.value !== 'system') {
                document.cookie = 'main_css_darkmode=' + (select.value === 'dark' ? '1' : '0') + '; path=/';
            }
            location.reload();
        });
        target.replaceChildren(select);
    }

    [setup_menu, setup_menu_close, setup_toc, setup_infobox, setup_table, setup_heading, setup_recent, setup_side, setup_skin_set].forEach((setup) => setup());
})();
