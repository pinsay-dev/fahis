// A stand-in for the Samsung API, loaded with targets.NAME.initScript before the app's own scripts.
window.tizen = {
  application: {
    getCurrentApplication: function () {
      return { appInfo: { id: 'FahisDemo0.classfocus' }, exit: function () {} };
    }
  },
  tvinputdevice: { registerKey: function () {}, unregisterKey: function () {} }
};
