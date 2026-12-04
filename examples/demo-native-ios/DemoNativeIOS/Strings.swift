import Foundation

enum Lang: String {
    case ar
    case en

    var toggled: Lang { self == .ar ? .en : .ar }
}

struct Strings {
    let title: String
    let toggle: String
    let userHint: String
    let passwordHint: String
    let login: String
    let errorRequired: String
    let mixed: String
    let delayStart: String
    let ready: String
    let openList: String
    let back: String
    private let itemPrefix: String

    func item(_ n: Int) -> String { "\(itemPrefix) \(n)" }

    static func table(_ lang: Lang) -> Strings {
        switch lang {
        case .ar:
            return Strings(
                title: "تسجيل الدخول",
                toggle: "English",
                userHint: "اسم المستخدم",
                passwordHint: "كلمة المرور",
                login: "دخول",
                errorRequired: "اسم المستخدم مطلوب",
                mixed: "رقم الطلب: ORD-2026-42",
                delayStart: "بدء التأخير",
                ready: "جاهز",
                openList: "فتح القائمة",
                back: "رجوع",
                itemPrefix: "عنصر")
        case .en:
            return Strings(
                title: "Sign in",
                toggle: "العربية",
                userHint: "User name",
                passwordHint: "Password",
                login: "Log in",
                errorRequired: "User name is required",
                mixed: "رقم الطلب: ORD-2026-42",
                delayStart: "Start delay",
                ready: "Ready",
                openList: "Open list",
                back: "Back",
                itemPrefix: "Item")
        }
    }
}
