package main

type RewardCommand struct {
	Reward string `json:"reward"`
}

type RewardOffer struct {
	Reward string `json:"reward"`
	Units  int64  `json:"units"`
}

type RewardOffers struct {
	Rewards []RewardOffer `json:"rewards"`
}

type RewardClaim struct {
	Reward   string `json:"reward"`
	Units    int64  `json:"units"`
	Credited bool   `json:"credited"`
	Balance  int64  `json:"balance"`
	Place    int64  `json:"place,omitempty"`
}

const RewardCount = 7

var DailyGame = "wurm"

const DailyCount = 5

var CampaignReward = "shovey.campaign-complete"

const CampaignFlatUnits = 5000000

var CampaignPlacesFrom = "2026-10-28 00:00:00"
var RewardNames [7]string = [7]string{"shovey.secret-chest", "shovey.campaign-complete", "wurm.daily-05", "wurm.daily-10", "wurm.daily-15", "wurm.daily-20", "wurm.daily-25"}
var RewardUnits [7]int64 = [7]int64{2000000, 5000000, 1000000, 2000000, 2000000, 2000000, 3000000}
var DailyNames [5]string = [5]string{"wurm.daily-05", "wurm.daily-10", "wurm.daily-15", "wurm.daily-20", "wurm.daily-25"}
var DailyDays [5]int64 = [5]int64{5, 10, 15, 20, 25}
var CampaignPlaces [3]int64 = [3]int64{10, 30, 100}
var CampaignUnits [4]int64 = [4]int64{100000000, 50000000, 20000000, 5000000}

func rewardHttpRequiredDays(reward string) int64 {
	for index := int32(0); index <= 4; index++ {
		if DailyNames[index] == reward {
			return DailyDays[index]
		}
	}
	return 0
}

func rewardHttpUnits(reward string) int64 {
	for index := int32(0); index <= 6; index++ {
		if RewardNames[index] == reward {
			return RewardUnits[index]
		}
	}
	return 0
}

func rewardHttpOfferUnits(database *Database, context Context, reward string) int64 {
	if reward != "shovey.campaign-complete" {
		return rewardHttpUnits(reward)
	}
	next := tokenRewardNextPlaceUnits(database, context, reward, CampaignPlaces[:3:3], CampaignUnits[:4:4])
	if next.Error != nil {
		return 0
	}
	return next.Value
}

func rewardHttpSettleCampaign(database *Database, context Context, signer PrivateKey) SettleResult {
	return tokenRewardSettlePlaces(database, context, signer, "shovey.campaign-complete", CampaignPlaces[:3:3], CampaignUnits[:4:4], 5000000, "2026-10-28 00:00:00")
}

func rewardHttpReadCommand(writer ResponseWriter, request *Request) RewardCommand {
	var command RewardCommand
	read := httpBodyReadJSON(writer, request, 1024)
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) || !identityValidNamespace(command.Reward) {
		command.Reward = ""
	}
	return command
}

func rewardHttpHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	if httpMethod(request) != "POST" {
		var offers RewardOffers
		offers.Rewards = make([]RewardOffer, 0)
		for index := int32(0); index <= 6; index++ {
			units := rewardHttpOfferUnits(accounts.Database, httpContext(request), RewardNames[index])
			if units <= 0 {
				responseError(writer, 503, "rewards unavailable")
				return
			}
			offers.Rewards = append(offers.Rewards, RewardOffer{Reward: RewardNames[index], Units: units})
		}
		responseJSON(writer, 200, offers)
		return
	}
	command := rewardHttpReadCommand(writer, request)
	if command.Reward == "" {
		responseError(writer, 400, "invalid reward")
		return
	}
	units := rewardHttpUnits(command.Reward)
	if units <= 0 {
		responseError(writer, 404, "unknown reward")
		return
	}
	required := rewardHttpRequiredDays(command.Reward)
	if required > 0 {
		counted := rewardCheckinCheckIn(accounts.Database, httpContext(request), user.Value, "wurm", timeUnix(timeNow()))
		if counted.Error != nil {
			responseError(writer, 503, "check-ins unavailable")
			return
		}
		if counted.Days < required {
			responseError(writer, 403, "check in on more consecutive days before claiming this reward")
			return
		}
	} else {
		eligibility := gameEvidenceEligible(accounts.Database, httpContext(request), user.Value, command.Reward)
		if eligibility.Error != nil {
			responseError(writer, 503, "completion archive unavailable")
			return
		}
		if !eligibility.Eligible {
			responseError(writer, 403, "sync complete evidence for every required level with at least 10 moves before claiming this reward")
			return
		}
	}
	var given RewardResult
	if command.Reward == "shovey.campaign-complete" {
		given = tokenRewardGiveByPlace(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, command.Reward, user.Value, CampaignPlaces[:3:3], CampaignUnits[:4:4])
	} else {
		given = tokenRewardGive(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, command.Reward, user.Value, units)
	}
	if given.Error != nil {
		responseError(writer, 503, "rewards unavailable")
		return
	}
	claim := RewardClaim{Reward: command.Reward, Units: given.Units, Credited: given.Credited, Balance: given.Balance, Place: given.Place}
	responseJSON(writer, 200, claim)
}
