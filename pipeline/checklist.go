package pipeline

// ChecklistItem is one point to check in a contract before signing.
type ChecklistItem struct {
	ID       string
	Title    string // Portuguese
	Question string // what to check, Portuguese
}

// ContractChecklistNote closes the checklist: the app points to
// professionals, it does not give legal or tax advice (section 4.9).
const ContractChecklistNote = "Este checklist não é aconselhamento jurídico nem fiscal. Antes de assinar, consulte um advogado e um contador."

// ContractChecklist returns the items to review in a contract before
// signing (section 4.9). The last item is ContractChecklistNote.
func ContractChecklist() []ChecklistItem {
	return []ChecklistItem{
		{"moeda", "Moeda", "Em que moeda o valor está definido (USD, BRL, EUR)? Quem assume a variação cambial?"},
		{"pagamento", "Forma de pagamento", "Como e quando o pagamento chega (Deel, Wise, transferência, invoice)? Há taxas de transferência ou conversão, e quem paga?"},
		{"rescisao", "Rescisão e aviso prévio", "Qual o prazo de aviso prévio para cada lado? Há multa ou pagamento na rescisão?"},
		{"propriedade_intelectual", "Propriedade intelectual", "O que é cedido à empresa? Projetos pessoais e open source feitos fora do horário ficam com você?"},
		{"exclusividade", "Exclusividade", "Há cláusula de exclusividade ou de não concorrência? Por quanto tempo e com que abrangência?"},
		{"ferias", "Férias e folgas", "Quantos dias de folga remunerada? Feriados de qual país valem?"},
		{"equipamento", "Equipamento", "A empresa fornece ou reembolsa notebook, monitor e internet? O equipamento precisa ser devolvido?"},
		{"profissional", "Consulte um profissional", ContractChecklistNote},
	}
}
