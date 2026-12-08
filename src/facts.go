package main

import (
	"math/rand/v2"
)

var strawberryFacts = []string{
	"Strawberries are often red",
	"Vic_Tortuga HATES strawbrerries",
	"You should eat strawberries",
	"This bot was not sponsored by strawberries",
	"Strawberries taste good, actually",
	"Botanically, the strawberry is not a berry, but an aggregate accessory fruit",
	"Each apparent seed on the outside of the strawberry is actually an achene, a botanical fruit with a seed inside it",
	"Raw strawberries are 91%% water",
	"It's spaghetti time",
	"Metallama was the singer in the live backing band for the Crazy Taxi speedrun at AGDQ 2025",
	"In the United Kingdom, strawberries and cream is a popular dessert at the Wimbledon tennis tournament",
	"The California Strawberry Commission is a state-chartered agency of the California Department of Food and Agriculture. Established by the California State Legislature in 1993, the commission replaced the California Strawberry Advisory Board",
	"Plant City, Florida, is known as the winter strawberry capital of the world and hosts the annual Florida Strawberry Festival in the late winter",
	"I'm gonna put some dirt in your eye",
	"This shit is bangin",
	"The horrors persist, but so do I",
}

func randomFact() string {
	return strawberryFacts[rand.IntN(len(strawberryFacts))]
}
