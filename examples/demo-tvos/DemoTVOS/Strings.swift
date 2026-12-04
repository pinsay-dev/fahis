import Foundation

enum Lang: String {
    case ar
    case en

    var toggled: Lang { self == .ar ? .en : .ar }
}

struct Strings {
    let title: String
    let toggle: String
    let search: String
    private let cardPrefix: String
    private let selectedPrefix: String
    private let selectedNone: String
    private let backPrefix: String

    func card(_ n: Int) -> String { "\(cardPrefix) \(n)" }
    var selectedNoneText: String { "\(selectedPrefix): \(selectedNone)" }
    func selected(_ n: Int) -> String { "\(selectedPrefix): \(card(n))" }
    func back(_ n: Int) -> String { "\(backPrefix): \(n)" }

    static func table(_ lang: Lang) -> Strings {
        switch lang {
        case .ar:
            return Strings(
                title: "فاحص تلفاز",
                toggle: "English",
                search: "ابحث",
                cardPrefix: "بطاقة",
                selectedPrefix: "المختار",
                selectedNone: "لا شيء",
                backPrefix: "رجوع")
        case .en:
            return Strings(
                title: "Fahis TV",
                toggle: "العربية",
                search: "Search",
                cardPrefix: "Card",
                selectedPrefix: "Selected",
                selectedNone: "none",
                backPrefix: "Back")
        }
    }
}
