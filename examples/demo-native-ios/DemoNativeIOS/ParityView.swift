import Photos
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
