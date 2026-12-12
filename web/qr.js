'use strict';
const qrInput = document.getElementById('qrfile');
const qrVideo = document.getElementById('camera');
let qrStream;
function stopCamera() {
  if (qrStream) qrStream.getTracks().forEach(track => track.stop());
  qrStream = null;
  qrVideo.srcObject = null;
  qrVideo.hidden = true;
  document.getElementById('cam').textContent = 'Scan with camera';
}
function decodeFrame(source, width, height) {
  const ratio = Math.min(1, 1600 / Math.max(width, height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(width * ratio));
  canvas.height = Math.max(1, Math.round(height * ratio));
  const ctx = canvas.getContext('2d', {willReadFrequently:true});
  ctx.drawImage(source, 0, 0, canvas.width, canvas.height);
  const frame = ctx.getImageData(0, 0, canvas.width, canvas.height);
  const qr = jsQR(frame.data, frame.width, frame.height);
  if (qr && qr.data.startsWith('maxshare:')) {
    window.scanned(qr.data);
    return true;
  }
  return false;
}
qrInput.onchange = async () => {
  const file = qrInput.files[0];
  qrInput.value = '';
  if (!file) return;
  try {
    if (file.size > 16 * 1024 * 1024) throw Error('Choose a QR image smaller than 16 MiB');
    const bitmap = await createImageBitmap(file);
    try { if (!decodeFrame(bitmap, bitmap.width, bitmap.height)) toast('No MAX Share invitation found in that image'); }
    finally { bitmap.close(); }
  } catch (error) { toast(error.message); }
};
document.getElementById('qrimage').onclick = () => qrInput.click();
document.getElementById('cam').onclick = async () => {
  if (qrStream) { stopCamera(); return; }
  try {
    qrStream = await navigator.mediaDevices.getUserMedia({video:{facingMode:'environment'},audio:false});
    qrVideo.srcObject = qrStream;
    qrVideo.hidden = false;
    await qrVideo.play();
    document.getElementById('cam').textContent = 'Stop camera';
    function read() {
      if (!qrStream) return;
      if (document.hidden || currentTab !== 'devices') { stopCamera(); return; }
      if (qrVideo.videoWidth && decodeFrame(qrVideo, qrVideo.videoWidth, qrVideo.videoHeight)) { stopCamera(); return; }
      setTimeout(read, 180);
    }
    read();
  } catch (error) { stopCamera(); toast(error.message); }
};
if (window.MaxDevice) {
  document.getElementById('qrimage').hidden = true;
  document.getElementById('cam').hidden = true;
}
window.addEventListener('pagehide', stopCamera);
