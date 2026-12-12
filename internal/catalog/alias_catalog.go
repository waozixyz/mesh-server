package catalog

type AliasOffer struct {
	Category string
	Units    int64
}

const DewUnits = 1000000
const FourCharacterDew = 100
const CommonDew = 250
const BrandDew = 1000

var CommonNames = "james michael john robert david william richard joseph thomas christopher\ncharles daniel matthew anthony mark steven andrew donald joshua paul kevin\nkenneth brian timothy ronald jason george edward jeffrey jacob ryan nicholas\ngary eric jonathan stephen larry justin benjamin scott brandon samuel\nalexander gregory patrick jack frank raymond dennis aaron\nmary patricia jennifer linda elizabeth barbara susan jessica karen sarah\nlisa nancy sandra ashley emily kimberly michelle donna margaret carol betty\namanda melissa deborah stephanie rebecca sharon cynthia laura kathleen\nangela emma shirley dorothy brenda nicole pamela samantha anna olivia\nkatherine christine debra rachel maria carolyn janet heather diane\nadam alex alice carlos diego eduardo elena felipe gabriel helena hugo isabel\njoao jose juan julia lucas lucia luisa luis manuel marcos mario martin\nmateo miguel natalia pablo paola pedro rafael ricardo sofia santiago valentina\n"
var CommonWords = "angel artist aurora beauty bitcoin black blessed blue boss brave breeze\nbuilder business butterfly captain champion cloud coffee creator crypto\ncrystal dance dark dream dragon earth energy explorer family fashion fire\nfitness flower forest freedom friend future galaxy gamer gaming garden\nghost golden grace green happy harmony health heart hello hero home hope\ninfinity island journey king legend light lion live love lucky magic master\nmeditation money moon mountain music nature ninja ocean peace phoenix photo\npixel planet player power prince princess queen rainbow rebel river rock\nroyal shadow silver smile snow soul space spirit star storm story studio\nsummer sunshine sweet tiger time travel tree universe violet water white\nwild wisdom wolf wonder world writer yellow yoga young zenith\nadmin administrator anonymous community contact developer founder guest\nhacker moderator news nobody test tester user username\nofficial owner premium privacy private public security shop store support\nsystem team verified wallet welcome\n"
var BrandWords = "adidas adobe airbnb alibaba amazon android anthropic apple aramco asics\nasus atlassian audi baidu binance booking burberry bytedance canon cartier\nchanel chatgpt chrome cisco claude cocacola coinbase costco dell dior discord\ndisney douyin dropbox ebay facebook fedex ferrari firefox ford github gmail\ngoogle gucci hermes hilton honda hsbc huawei hyundai ikea instagram intel\nintuit krypton lego lenovo linkedin linux loreal louisvuitton mastercard\nmcdonalds mercedes meta microsoft netflix nike nintendo nissan notion nvidia\nopenai oracle paypal pepsi pinterest playstation porsche prada qualcomm\nreddit rolex salesforce samsung sephora shopify siemens snapchat sony\nspotify starbucks steam stripe subaru tencent tesla tiktok toyota twitch\nuber uniqlo verizon visa volkswagen walmart whatsapp wikipedia windows xbox\nxiaomi yahoo youtube zara zoom\nmesh inbe kryon shovey waozi wurm ziran\n"

func aliasCatalogHas(words string, alias string) bool {
	var start int64 = 0
	for index := int64(0); index < int64(len(words)); index++ {
		octet := words[index]
		if octet == 32 || octet == 10 {
			if index > start && words[start:index] == alias {
				return true
			}
			start = index + 1
		}
	}
	return start < int64(len(words)) && words[start:] == alias
}

func AliasCatalogFind(alias string) AliasOffer {
	var result AliasOffer
	if aliasCatalogHas("adidas adobe airbnb alibaba amazon android anthropic apple aramco asics\nasus atlassian audi baidu binance booking burberry bytedance canon cartier\nchanel chatgpt chrome cisco claude cocacola coinbase costco dell dior discord\ndisney douyin dropbox ebay facebook fedex ferrari firefox ford github gmail\ngoogle gucci hermes hilton honda hsbc huawei hyundai ikea instagram intel\nintuit krypton lego lenovo linkedin linux loreal louisvuitton mastercard\nmcdonalds mercedes meta microsoft netflix nike nintendo nissan notion nvidia\nopenai oracle paypal pepsi pinterest playstation porsche prada qualcomm\nreddit rolex salesforce samsung sephora shopify siemens snapchat sony\nspotify starbucks steam stripe subaru tencent tesla tiktok toyota twitch\nuber uniqlo verizon visa volkswagen walmart whatsapp wikipedia windows xbox\nxiaomi yahoo youtube zara zoom\nmesh inbe kryon shovey waozi wurm ziran\n",
		alias) {
		result.Category = "brand"
		result.Units = 1000000000
	} else {
		if aliasCatalogHas("james michael john robert david william richard joseph thomas christopher\ncharles daniel matthew anthony mark steven andrew donald joshua paul kevin\nkenneth brian timothy ronald jason george edward jeffrey jacob ryan nicholas\ngary eric jonathan stephen larry justin benjamin scott brandon samuel\nalexander gregory patrick jack frank raymond dennis aaron\nmary patricia jennifer linda elizabeth barbara susan jessica karen sarah\nlisa nancy sandra ashley emily kimberly michelle donna margaret carol betty\namanda melissa deborah stephanie rebecca sharon cynthia laura kathleen\nangela emma shirley dorothy brenda nicole pamela samantha anna olivia\nkatherine christine debra rachel maria carolyn janet heather diane\nadam alex alice carlos diego eduardo elena felipe gabriel helena hugo isabel\njoao jose juan julia lucas lucia luisa luis manuel marcos mario martin\nmateo miguel natalia pablo paola pedro rafael ricardo sofia santiago valentina\n",
			alias) || aliasCatalogHas("angel artist aurora beauty bitcoin black blessed blue boss brave breeze\nbuilder business butterfly captain champion cloud coffee creator crypto\ncrystal dance dark dream dragon earth energy explorer family fashion fire\nfitness flower forest freedom friend future galaxy gamer gaming garden\nghost golden grace green happy harmony health heart hello hero home hope\ninfinity island journey king legend light lion live love lucky magic master\nmeditation money moon mountain music nature ninja ocean peace phoenix photo\npixel planet player power prince princess queen rainbow rebel river rock\nroyal shadow silver smile snow soul space spirit star storm story studio\nsummer sunshine sweet tiger time travel tree universe violet water white\nwild wisdom wolf wonder world writer yellow yoga young zenith\nadmin administrator anonymous community contact developer founder guest\nhacker moderator news nobody test tester user username\nofficial owner premium privacy private public security shop store support\nsystem team verified wallet welcome\n",
			alias) {
			result.Category = "common"
			result.Units = 250000000
		} else if len(alias) == 4 {
			result.Category = "four_character"
			result.Units = 100000000
		} else {
			result.Category = "standard"
		}
	}
	return result
}
