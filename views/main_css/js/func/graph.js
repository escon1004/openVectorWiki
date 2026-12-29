"use strict";

for(const svg of document.querySelectorAll('.opennamu_graph_view svg')) {
    const full = svg.viewBox.baseVal;
    const [left, top, width, height] = [full.x, full.y, full.width, full.height];
    const pointer_map = new Map();
    let scale = 1;
    let x = left;
    let y = top;
    let moved = false;

    const draw = () => {
        x = Math.min(Math.max(x, left), left + width - width / scale);
        y = Math.min(Math.max(y, top), top + height - height / scale);
        svg.setAttribute('viewBox', [x, y, width / scale, height / scale].join(' '));
        svg.classList.toggle('opennamu_graph_zoom', scale > 1);
    };
    const zoom = (next, client_x, client_y) => {
        const rect = svg.getBoundingClientRect();
        const rate_x = (client_x - rect.left) / rect.width;
        const rate_y = (client_y - rect.top) / rect.height;
        next = Math.min(Math.max(next, 1), 6);
        x += rate_x * width * (1 / scale - 1 / next);
        y += rate_y * height * (1 / scale - 1 / next);
        scale = next;
        draw();
    };
    const pan = (move_x, move_y) => {
        const rate = width / scale / svg.getBoundingClientRect().width;
        x -= move_x * rate;
        y -= move_y * rate;
        draw();
    };
    const gesture = () => {
        const [first, second] = [...pointer_map.values()];
        return {
            x: (first.x + second.x) / 2,
            y: (first.y + second.y) / 2,
            size: Math.max(Math.hypot(first.x - second.x, first.y - second.y), 1)
        };
    };

    svg.addEventListener('wheel', (event) => {
        if(scale === 1 && event.deltaY > 0) {
            return;
        }
        event.preventDefault();
        const delta = event.deltaMode === 1 ? event.deltaY * 33 : event.deltaY;
        zoom(scale * Math.exp(-Math.min(Math.max(delta, -200), 200) * 0.002), event.clientX, event.clientY);
    }, { passive: false });

    svg.addEventListener('touchstart', (event) => {
        if(event.touches.length > 1) {
            event.preventDefault();
        }
    }, { passive: false });

    svg.addEventListener('pointerdown', (event) => {
        if(event.button !== 0) {
            return;
        }
        if(pointer_map.size === 0) {
            moved = false;
        }
        pointer_map.set(event.pointerId, { x: event.clientX, y: event.clientY });
    });
    svg.addEventListener('pointermove', (event) => {
        const last = pointer_map.get(event.pointerId);
        if(!last) {
            return;
        }
        const next = { x: event.clientX, y: event.clientY };
        if(!moved && pointer_map.size === 1 && Math.hypot(next.x - last.x, next.y - last.y) < 5) {
            return;
        }
        if(!moved) {
            moved = true;
            for(const id of pointer_map.keys()) {
                svg.setPointerCapture(id);
            }
        }
        if(pointer_map.size === 2) {
            const before = gesture();
            pointer_map.set(event.pointerId, next);
            const after = gesture();
            pan(after.x - before.x, after.y - before.y);
            zoom(scale * after.size / before.size, after.x, after.y);
            return;
        }
        pointer_map.set(event.pointerId, next);
        if(pointer_map.size === 1) {
            pan(next.x - last.x, next.y - last.y);
        }
    });
    for(const name of ['pointerup', 'pointercancel', 'pointerleave']) {
        svg.addEventListener(name, (event) => pointer_map.delete(event.pointerId));
    }

    for(const button of document.querySelectorAll('.opennamu_graph_button button')) {
        button.addEventListener('click', () => {
            const rect = svg.getBoundingClientRect();
            if(rect.width === 0) {
                return;
            }
            const show_top = Math.max(rect.top, 0);
            const show_bottom = Math.min(rect.bottom, window.innerHeight);
            zoom(scale * Number(button.value), rect.left + rect.width / 2, (show_top + show_bottom) / 2);
        });
    }

    svg.addEventListener('dragstart', (event) => event.preventDefault());
    svg.addEventListener('click', (event) => {
        if(moved) {
            event.preventDefault();
        }
    }, true);
}
