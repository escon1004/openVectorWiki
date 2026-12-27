"use strict";

(function() {
    const system = localStorage.getItem('main_css_use_sys_darkmode') !== '0';
    const current = /(?:^|; )main_css_darkmode=1/.test(document.cookie);
    const dark = matchMedia('(prefers-color-scheme: dark)').matches;
    if(system && current !== dark) {
        document.cookie = 'main_css_darkmode=' + (dark ? '1' : '0') + '; path=/';
        if(document.cookie.includes('main_css_darkmode=' + (dark ? '1' : '0'))) {
            location.reload();
        }
    }
})();
