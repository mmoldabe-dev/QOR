import { describe, expect, it } from 'vitest'
import { intentOutputs, kindNeedsSignature, outputsMatch, proposalKindLabel, proposalOutputs } from './proposals'

describe('kindNeedsSignature', () => {
  it('подпись нужна только видам с переводом в сеть', () => {
    expect(['spend', 'loan', 'reimbursement', 'closing'].every((k) => kindNeedsSignature(k as 'spend'))).toBe(true)
    expect(kindNeedsSignature('pot_transfer')).toBe(false)
    expect(kindNeedsSignature('loan_writeoff')).toBe(false)
  })
})

describe('proposalKindLabel', () => {
  it('уточняет направление переноса в копилку', () => {
    expect(proposalKindLabel({ kind: 'pot_transfer', direction: 'to_pot' })).toBe('В копилку')
    expect(proposalKindLabel({ kind: 'pot_transfer', direction: 'from_pot' })).toBe('Из копилки')
    expect(proposalKindLabel({ kind: 'closing' })).toBe('Выплата при закрытии')
  })
})

describe('proposalOutputs', () => {
  it('один получатель собирается из recipient и суммы', () => {
    expect(proposalOutputs({ recipient: 'utest1a', amount_zat: '100' })).toEqual([{ address: 'utest1a', amountZat: '100' }])
  })

  it('closing берёт выходы по участникам', () => {
    const outputs = [
      { member_id: 'm1', address: 'utest1a', amount_zat: '60' },
      { member_id: 'm2', address: 'utest1b', amount_zat: '40' },
    ]
    expect(proposalOutputs({ outputs, amount_zat: '100' })).toEqual([
      { address: 'utest1a', amountZat: '60' },
      { address: 'utest1b', amountZat: '40' },
    ])
  })

  it('перенос и списание не дают выходов', () => {
    expect(proposalOutputs({ amount_zat: '100' })).toEqual([])
  })
})

describe('outputsMatch', () => {
  const a = { address: 'utest1a', amountZat: '60' }
  const b = { address: 'utest1b', amountZat: '40' }

  it('порядок не важен', () => {
    expect(outputsMatch([a, b], [b, a])).toBe(true)
  })

  it('отличие в сумме или адресе — несовпадение', () => {
    expect(outputsMatch([a], [{ ...a, amountZat: '61' }])).toBe(false)
    expect(outputsMatch([a], [{ ...a, address: 'utest1x' }])).toBe(false)
    expect(outputsMatch([a, b], [a])).toBe(false)
  })

  it('намерение подписи читается так же, как заявка', () => {
    expect(intentOutputs({ recipient: 'utest1a', amount_zat: '60' })).toEqual([a])
    expect(intentOutputs({ outputs: [{ member_id: 'm', address: 'utest1a', amount_zat: '60' }] })).toEqual([a])
    expect(intentOutputs({})).toEqual([])
  })
})
