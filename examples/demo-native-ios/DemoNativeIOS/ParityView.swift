import AVFoundation
import Photos
import PhotosUI
import SwiftUI

/// Arabic-Indic digits for a number (٠–٩), the way the Android twin shows counters.
func arabicIndic(_ n: Int) -> String {
    let digits = Array("٠١٢٣٤٥٦٧٨٩")
    return String(String(n).map { c in c.wholeNumberValue.map { digits[$0] } ?? c })
}

/// The query of the last fahisdemo://parity link; the screen reads it live (a pushed destination keeps its first value).
@MainActor
final class LinkState: ObservableObject {
    @Published var query: String?
}

/// The Parity screen: the iOS twin of the Android ParityActivity (same identifiers and texts) for the matching,
/// digits, new-action, control-flow and swipe-until checks. No clear_state, back key or visits counter on iOS.
struct ParityView: View {
    @ObservedObject var link: LinkState
    let onBack: () -> Void

    @State private var versionText = "الإصدار ١٫٢"
    @State private var field = ""
    @State private var submitted = ""
    @State private var showBanner = false
    @State private var bannerTask: Task<Void, Never>?
    @State private var counter = 0
    @State private var mediaCount = "صور: ٠"

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 8) {
                Button("رجوع", action: onBack)
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("parity_back")

                line(link.query ?? "لا رابط", id: "link_params")
                line("مُسْتَخْدِمٌ جَدِيدٌ", id: "ar_tashkeel")
                line("كلاسيـــك رايق", id: "ar_tatweel")
                line("الخطوة ١ من ٣", id: "ar_step")
                line("\u{200F}تبوك ٢٤°", id: "ar_bidi")
                line("قطعة عيّنة", id: "ar_marbuta")
                line(versionText, id: "version_text")
                Button("أرقام لاتينية") { versionText = "الإصدار 1.2" }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("toggle_latin")

                TextField("اكتب هنا", text: $field)
                    .textFieldStyle(.roundedBorder)
                    .autocorrectionDisabled()
                    .textInputAutocapitalization(.never)
                    .submitLabel(.done)
                    .onSubmit { submitted = "تم: " + field }
                    .accessibilityIdentifier("field")
                line(submitted, id: "submitted")

                Button("أظهر لاحقًا") {
                    bannerTask?.cancel()
                    showBanner = false
                    bannerTask = Task {
                        try? await Task.sleep(nanoseconds: 8_000_000_000)
                        if !Task.isCancelled { showBanner = true }
                    }
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("show_later")
                if showBanner {
                    line("ظهرت الرسالة", id: "late_banner")
                }

                Button("زِد") { counter += 1 }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("inc")
                line("العدد " + arabicIndic(counter), id: "counter")

                ScrollViewReader { proxy in
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: 0) {
                            ForEach(1...20, id: \.self) { n in
                                Button("شريحة " + arabicIndic(n)) {}
                                    .buttonStyle(.bordered)
                                    .frame(width: 120)
                                    .id(n)
                                    .accessibilityIdentifier(String(format: "chip_%02d", n))
                            }
                        }
                    }
                    // RTL: chip_01 sits at the right edge, the later chips continue to the left.
                    .onAppear { proxy.scrollTo(1, anchor: UnitPoint(x: 1, y: 0.5)) }
                }
                .accessibilityIdentifier("chips_row")

                ForEach(1...40, id: \.self) { n in
                    if n == 40 {
                        line("صف " + arabicIndic(n), id: "row_end")
                    } else {
                        Text("صف " + arabicIndic(n))
                            .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
                    }
                }

                Button("عدّ الصور") { mediaCount = "صور: " + countImages() }
                    .buttonStyle(.bordered)
                    .accessibilityIdentifier("count_media")
                line(mediaCount, id: "media_count")
            }
            .padding(16)
        }
        .accessibilityIdentifier("parity_scroll")
    }

    /// A text the tree reports with the same string as name and as text.
    private func line(_ text: String, id: String) -> some View {
        Text(text)
            .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(text)
            .accessibilityValue(text)
            .accessibilityIdentifier(id)
    }

    /// The number of images in the photo library as Arabic-Indic digits; "بلا إذن" when access is not granted.
    private func countImages() -> String {
        switch PHPhotoLibrary.authorizationStatus(for: .readWrite) {
        case .authorized, .limited:
            return arabicIndic(PHAsset.fetchAssets(with: .image, options: nil).count)
        default:
            return "بلا إذن"
        }
    }
}

// MARK: - Picker screen (system photo picker and camera permission)

/// Presents the system photo picker (PHPickerViewController, out of process) the way UIKit apps and Expo do.
struct SystemPhotoPicker: UIViewControllerRepresentable {
    let done: (Int?) -> Void // nil: cancelled; n: n items picked

    func makeUIViewController(context: Context) -> PHPickerViewController {
        var config = PHPickerConfiguration()
        config.filter = .images
        config.selectionLimit = 1
        let picker = PHPickerViewController(configuration: config)
        picker.delegate = context.coordinator
        return picker
    }

    func updateUIViewController(_ uiViewController: PHPickerViewController, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(done: done) }

    final class Coordinator: NSObject, PHPickerViewControllerDelegate {
        let done: (Int?) -> Void
        init(done: @escaping (Int?) -> Void) { self.done = done }
        func picker(_ picker: PHPickerViewController, didFinishPicking results: [PHPickerResult]) {
            done(results.isEmpty ? nil : results.count)
        }
    }
}

/// Presents the legacy system picker (UIImagePickerController, photo library, editing on), which UIKit hosts in a
/// separate system process: the path Expo's image picker takes when allowsEditing is true.
struct LegacyPhotoPicker: UIViewControllerRepresentable {
    let done: (Int?) -> Void // nil: cancelled; 1: a photo picked

    func makeUIViewController(context: Context) -> UIImagePickerController {
        let picker = UIImagePickerController()
        picker.sourceType = .photoLibrary
        picker.mediaTypes = ["public.image"]
        picker.allowsEditing = true
        picker.delegate = context.coordinator
        return picker
    }

    func updateUIViewController(_ uiViewController: UIImagePickerController, context: Context) {}

    func makeCoordinator() -> Coordinator { Coordinator(done: done) }

    final class Coordinator: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
        let done: (Int?) -> Void
        init(done: @escaping (Int?) -> Void) { self.done = done }
        func imagePickerController(_ picker: UIImagePickerController,
                                   didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
            done(1)
        }
        func imagePickerControllerDidCancel(_ picker: UIImagePickerController) { done(nil) }
    }
}

/// Presents the legacy picker exactly as Expo's image picker does: UIKit present() from the top view controller with
/// the automatic presentation style.
@MainActor
final class LegacyPickerPresenter: NSObject, UIImagePickerControllerDelegate, UINavigationControllerDelegate {
    static let shared = LegacyPickerPresenter()
    private var done: ((Int?) -> Void)?

    func present(done: @escaping (Int?) -> Void) {
        guard let scene = UIApplication.shared.connectedScenes.first as? UIWindowScene,
              var top = scene.windows.first(where: { $0.isKeyWindow })?.rootViewController else { return }
        while let next = top.presentedViewController { top = next }
        let picker = UIImagePickerController()
        picker.sourceType = .photoLibrary
        picker.mediaTypes = ["public.image"]
        picker.allowsEditing = true
        picker.modalPresentationStyle = .automatic
        picker.delegate = self
        self.done = done
        top.present(picker, animated: true)
    }

    func imagePickerController(_ picker: UIImagePickerController,
                               didFinishPickingMediaWithInfo info: [UIImagePickerController.InfoKey: Any]) {
        picker.dismiss(animated: true)
        done?(1)
    }

    func imagePickerControllerDidCancel(_ picker: UIImagePickerController) {
        picker.dismiss(animated: true)
        done?(nil)
    }
}

/// A label nested `levels` UIKit views deep (each level has an identifier, so the accessibility tree keeps it), the
/// way React Native wraps every screen: a tree deeper than WebDriverAgent's default snapshot depth of 50.
struct DeepNest: UIViewRepresentable {
    let levels: Int

    func makeUIView(context: Context) -> UIView {
        let root = UIView()
        var parent = root
        for i in 1...levels {
            let v = UIView()
            v.accessibilityIdentifier = "deep_\(i)"
            v.translatesAutoresizingMaskIntoConstraints = false
            parent.addSubview(v)
            NSLayoutConstraint.activate([
                v.leadingAnchor.constraint(equalTo: parent.leadingAnchor),
                v.trailingAnchor.constraint(equalTo: parent.trailingAnchor),
                v.topAnchor.constraint(equalTo: parent.topAnchor),
                v.bottomAnchor.constraint(equalTo: parent.bottomAnchor),
            ])
            parent = v
        }
        let label = UILabel()
        label.text = "عميق"
        label.accessibilityIdentifier = "deep_end"
        label.translatesAutoresizingMaskIntoConstraints = false
        parent.addSubview(label)
        NSLayoutConstraint.activate([
            label.leadingAnchor.constraint(equalTo: parent.leadingAnchor),
            label.centerYAnchor.constraint(equalTo: parent.centerYAnchor),
        ])
        return root
    }

    func updateUIView(_ uiView: UIView, context: Context) {}
}

/// The Picker screen: opens the system photo picker (pick_result says what came back) and asks for the camera
/// (camera_status says the permission state), so tests can drive the picker and reset the permission.
struct PickerView: View {
    let onBack: () -> Void
    @State private var showPicker = false
    @State private var pickResult = "لا شيء"
    @State private var cameraStatus = PickerView.cameraText()

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Button("رجوع", action: onBack)
                .buttonStyle(.bordered)
                .accessibilityIdentifier("picker_back")
            Button("اختر صورة") { showPicker = true }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("pick_photo")
            Button("اختر صورة وقصّها") {
                LegacyPickerPresenter.shared.present { n in
                    pickResult = n.map { "اخترت " + arabicIndic($0) } ?? "أُلغي"
                }
            }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("pick_photo_legacy")
            line(pickResult, id: "pick_result")
            Button("اطلب الكاميرا") {
                AVCaptureDevice.requestAccess(for: .video) { _ in
                    DispatchQueue.main.async { cameraStatus = PickerView.cameraText() }
                }
            }
            .buttonStyle(.bordered)
            .accessibilityIdentifier("ask_camera")
            line(cameraStatus, id: "camera_status")
            DeepNest(levels: 45)
                .frame(height: 40)
            Spacer()
        }
        .padding(16)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .onAppear { cameraStatus = PickerView.cameraText() }
        .sheet(isPresented: $showPicker) {
            SystemPhotoPicker { n in
                showPicker = false
                pickResult = n.map { "اخترت " + arabicIndic($0) } ?? "أُلغي"
            }
        }
    }

    private func line(_ text: String, id: String) -> some View {
        Text(text)
            .frame(maxWidth: .infinity, minHeight: 28, alignment: .leading)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(text)
            .accessibilityValue(text)
            .accessibilityIdentifier(id)
    }

    /// The camera permission state in words: لم يُسأل (not determined), مسموح, مرفوض, مقيّد.
    static func cameraText() -> String {
        switch AVCaptureDevice.authorizationStatus(for: .video) {
        case .notDetermined: return "الكاميرا: لم يُسأل"
        case .authorized: return "الكاميرا: مسموح"
        case .denied: return "الكاميرا: مرفوض"
        default: return "الكاميرا: مقيّد"
        }
    }
}
