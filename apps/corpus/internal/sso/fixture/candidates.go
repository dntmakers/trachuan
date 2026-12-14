package fixture

func Candidates() []string {
	const host = "https://sso.agc.gov.sg"
	return []string{
		host + "/robots.txt", host + "/", host + "/Terms-of-Use", host + "/Help/FAQ",
		host + "/Browse/Act/Current/A?PageSize=100", host + "/Browse/Act/Current/S?PageSize=100", host + "/Browse/SL/Current/A?PageSize=100", host + "/Browse/SL/Current/S?PageSize=100", host + "/Browse/SL/Current/S?PageSize=100&PageIndex=2", host + "/Browse/SL/Revoked/S?PageSize=100",
		host + "/Act/PSA2019", host + "/Act/PSA2019?ValidDate=20200128", host + "/Act/PSA2019?ValidDate=20240404", host + "/Act/PSA2019?ProvIds=Sc1-", host + "/Act/BA1970", host + "/Act/PDPA2012", host + "/Act/CA2018", host + "/SL/PSA2019-S810-2019", host + "/SL/PSA2019-S810-2019/Historical/20200128", host + "/SL/PDPA2012-S63-2021", host + "/SL/PDPA2012-S64-2021", host + "/Acts-Supp/2-2019/Published/20190220", host + "/Act/PSA2019?WholeDoc=1",
	}
}
